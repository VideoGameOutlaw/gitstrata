package analyze

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"github.com/VideoGameOutlaw/gitstrata/internal/gitlog"
)

const (
	// Git's own rules: a blob is binary if its first 8000 bytes hold a NUL or
	// if it is at least core.bigFileThreshold bytes long.
	binaryProbe  = 8000
	bigFileBytes = 512 << 20
	maxBlobCache = 1 << 18
)

// blobInfo is what the analyser needs to know about file content.
type blobInfo struct {
	lines  int
	binary bool
}

// blobCache shares blob facts between workers. Content is never kept.
type blobCache struct {
	mu sync.Mutex
	m  map[string]blobInfo
}

func (c *blobCache) get(oid string) (blobInfo, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b, ok := c.m[oid]
	return b, ok
}

func (c *blobCache) put(oid string, b blobInfo) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil || len(c.m) >= maxBlobCache {
		c.m = make(map[string]blobInfo)
	}
	c.m[oid] = b
}

// blobReader answers blobInfo questions through one `git cat-file --batch`.
type blobReader struct {
	g     git
	ctx   context.Context
	cache *blobCache
	proc  *process
	buf   []byte
}

func (r *blobReader) close() error {
	if r.proc == nil {
		return nil
	}
	err := r.proc.finish()
	r.proc = nil
	return err
}

// describe returns facts for every object id, in order.
func (r *blobReader) describe(oids []string) ([]blobInfo, error) {
	out := make([]blobInfo, len(oids))
	var ask []int
	for i, oid := range oids {
		if info, ok := r.cache.get(oid); ok {
			out[i] = info
		} else {
			ask = append(ask, i)
		}
	}
	if len(ask) == 0 {
		return out, nil
	}
	if r.proc == nil {
		p, err := startProcess(r.g, r.ctx, "cat-file", "--batch")
		if err != nil {
			return nil, err
		}
		r.proc = p
		r.buf = make([]byte, 64<<10)
	}
	var req strings.Builder
	for _, i := range ask {
		req.WriteString(oids[i])
		req.WriteByte('\n')
	}
	written := r.proc.send(req.String())
	for _, i := range ask {
		info, err := r.read(oids[i])
		if err != nil {
			return nil, r.proc.fail(err)
		}
		r.cache.put(oids[i], info)
		out[i] = info
	}
	if err := <-written; err != nil {
		return nil, r.proc.fail(err)
	}
	return out, nil
}

func (r *blobReader) read(oid string) (blobInfo, error) {
	br := r.proc.out
	header, err := br.ReadString('\n')
	if err != nil {
		return blobInfo{}, err
	}
	f := strings.Fields(header)
	if len(f) != 3 || f[1] != "blob" {
		return blobInfo{}, fmt.Errorf("object %s cannot be read as a file: %q", shortHash(oid), strings.TrimSpace(header))
	}
	size, err := strconv.ParseInt(f[2], 10, 64)
	if err != nil {
		return blobInfo{}, err
	}
	info := blobInfo{binary: size >= bigFileBytes}
	var pos int64
	var last byte
	for pos < size {
		want := int64(len(r.buf))
		if want > size-pos {
			want = size - pos
		}
		chunk := r.buf[:want]
		if _, err := io.ReadFull(br, chunk); err != nil {
			return blobInfo{}, err
		}
		if pos < binaryProbe && !info.binary {
			probe := chunk
			if int64(len(probe)) > binaryProbe-pos {
				probe = probe[:binaryProbe-pos]
			}
			info.binary = bytes.IndexByte(probe, 0) >= 0
		}
		if !info.binary {
			info.lines += bytes.Count(chunk, []byte{'\n'})
		}
		last = chunk[want-1]
		pos += want
	}
	if info.binary {
		info.lines = 0
	} else if size > 0 && last != '\n' {
		info.lines++
	}
	if b, err := br.ReadByte(); err != nil || b != '\n' {
		return blobInfo{}, fmt.Errorf("object %s has an unexpected length", shortHash(oid))
	}
	return info, nil
}

// process is a long-running git command that answers requests on stdin.
type process struct {
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    *bufio.Reader
	stderr tail
	done   bool
	err    error
}

func startProcess(g git, ctx context.Context, args ...string) (*process, error) {
	p := &process{cmd: g.command(ctx, args...)}
	p.cmd.Stderr = &p.stderr
	var err error
	if p.in, err = p.cmd.StdinPipe(); err != nil {
		return nil, err
	}
	stdout, err := p.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	p.out = bufio.NewReaderSize(stdout, 256<<10)
	if err := p.cmd.Start(); err != nil {
		return nil, err
	}
	return p, nil
}

// send writes a request in the background, because git starts answering before
// it has read everything.
func (p *process) send(s string) <-chan error {
	done := make(chan error, 1)
	go func() {
		_, err := io.WriteString(p.in, s)
		done <- err
	}()
	return done
}

// finish closes stdin and waits for a clean exit.
func (p *process) finish() error {
	if p.done {
		return p.err
	}
	p.done = true
	_ = p.in.Close()
	_, copyErr := io.Copy(io.Discard, p.out)
	if err := p.cmd.Wait(); err != nil {
		p.err = gitError(err, &p.stderr)
	} else {
		p.err = copyErr
	}
	return p.err
}

// fail stops the process and explains err. When the stream ended because git
// died, git's own message is returned instead of the parse error it caused.
func (p *process) fail(err error) error {
	if p.done {
		return err
	}
	died := errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, gitlog.ErrTruncated) || errors.Is(err, syscall.EPIPE)
	if !died {
		_ = p.cmd.Process.Kill()
	}
	if werr := p.finish(); died && werr != nil {
		return werr
	}
	if died {
		return gitlog.ErrTruncated
	}
	return err
}
