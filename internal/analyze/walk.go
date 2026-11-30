package analyze

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"runtime"
	"strings"
	"sync"

	"github.com/VideoGameOutlaw/gitstrata/internal/gitlog"
	"github.com/VideoGameOutlaw/gitstrata/internal/lineage"
)

// A diff depends only on two trees, so the diffs of different commits can be
// computed at the same time. Workers each own a few long-running git processes
// and reduce one chunk of consecutive commits to file operations; the caller
// applies the chunks in order. The number of chunks in flight is bounded.

const (
	maxChunk   = 16
	maxWorkers = 8
	minAhead   = 64 // commits that may be ready but not yet applied
	sentinel   = "gitstrata-end-of-chunk"
)

type opKind uint8

const (
	opDrop    opKind = iota // oldPath is gone
	opCreate                // newPath appears with lines new lines
	opEdit                  // text to text, possibly renamed
	opRewrite               // content replaced by lines new lines
	opNonText               // newPath is binary, a symlink or a submodule
)

// fileOp is one change to the model.
type fileOp struct {
	kind             opKind
	oldPath, newPath string
	oldOID, newOID   string
	edits            []lineage.Edit
	lines            int
}

type chunk struct {
	first int
	n     int
	ops   [][]fileOp
	err   error
	ready chan struct{}
}

// patchArgs is every diff option that could otherwise come from configuration,
// the environment or a git version default.
var patchArgs = []string{
	"diff-tree", "--stdin", "-r", "--root", "--format=" + gitlog.PatchFormat,
	"--encoding=UTF-8", "--no-color", "--no-ext-diff", "--no-textconv", "--ignore-submodules=none",
}

func patchCommand() []string {
	return append(append([]string(nil), patchArgs...),
		"-p", "-U0", "--inter-hunk-context=0", "-M50%", "-l1000", "--full-index",
		"--src-prefix=a/", "--dst-prefix=b/", "--submodule=short",
		"--diff-algorithm=myers", "--indent-heuristic", "--diff-filter=MRT")
}

func rawCommand() []string {
	return append(append([]string(nil), patchArgs...),
		"--raw", "--no-abbrev", "--no-renames", "--diff-filter=AD")
}

// plan picks the number of workers and the chunk size. Small chunks spread
// expensive neighbouring commits; large ones cost fewer pipe round trips.
func plan(jobs, commits int) (workers, size int) {
	workers = jobs
	if workers <= 0 {
		workers = min(runtime.GOMAXPROCS(0), maxWorkers)
	}
	size = max(1, min(commits/(workers*64), maxChunk))
	workers = max(1, min(workers, commits/8))
	return workers, size
}

// walkOps calls apply for every commit in order.
func walkOps(g git, raw []gitlog.Commit, jobs int, apply func(ci int, ops []fileOp, blobs *blobReader) error) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	workers, size := plan(jobs, len(raw))
	cache := &blobCache{}
	work := make(chan *chunk)
	ordered := make(chan *chunk, max(workers*2, minAhead/size))
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := &worker{g: g, ctx: ctx, raw: raw, blobs: &blobReader{g: g, ctx: ctx, cache: cache}}
			for c := range work {
				if c.err = ctx.Err(); c.err == nil {
					c.err = w.run(c)
				}
				close(c.ready)
			}
			w.close()
		}()
	}
	go func() {
		defer close(work)
		defer close(ordered)
		for at := 0; at < len(raw); at += size {
			c := &chunk{first: at, n: min(size, len(raw)-at), ready: make(chan struct{})}
			// Entering the ordered queue first bounds the work in flight.
			select {
			case ordered <- c:
			case <-ctx.Done():
				return
			}
			work <- c
		}
	}()

	blobs := &blobReader{g: g, ctx: ctx, cache: cache}
	var err error
	for c := range ordered {
		<-c.ready
		if err == nil {
			err = c.err
		}
		for i := 0; i < c.n && err == nil; i++ {
			err = apply(c.first+i, c.ops[i], blobs)
		}
		if err != nil {
			cancel()
		}
		c.ops = nil
	}
	cancelled := err != nil
	if cerr := blobs.close(); err == nil && !cancelled {
		err = cerr
	}
	wg.Wait()
	return err
}

type worker struct {
	g     git
	ctx   context.Context
	raw   []gitlog.Commit
	blobs *blobReader
	patch *process
	tree  *process
}

func (w *worker) close() {
	if w.patch != nil {
		_ = w.patch.finish()
	}
	if w.tree != nil {
		_ = w.tree.finish()
	}
	_ = w.blobs.close()
}

func (w *worker) run(c *chunk) error {
	if w.patch == nil {
		p, err := startProcess(w.g, w.ctx, patchCommand()...)
		if err != nil {
			return err
		}
		w.patch = p
	}
	if w.tree == nil {
		p, err := startProcess(w.g, w.ctx, rawCommand()...)
		if err != nil {
			return err
		}
		w.tree = p
	}
	var req bytes.Buffer
	index := make(map[string]int, c.n)
	for i := 0; i < c.n; i++ {
		commit := &w.raw[c.first+i]
		index[commit.Hash] = i
		req.WriteString(commit.Hash)
		if len(commit.Parents) > 0 {
			// Naming the parent makes git compare with it alone, also for merges.
			req.WriteByte(' ')
			req.WriteString(commit.Parents[0])
		}
		req.WriteByte('\n')
	}
	// diff-tree copies a line that is not an object id to its output and
	// flushes, which marks the end of the chunk without closing the pipe.
	req.WriteString(sentinel + "\n")

	patches := make([][]gitlog.FileChange, c.n)
	patchDone := make(chan error, 1)
	go func() {
		sent := w.patch.send(req.String())
		err := gitlog.ReadPatches(w.patch.out, sentinel, func(hash string, files []gitlog.FileChange) error {
			i, ok := index[hash]
			if !ok {
				return fmt.Errorf("unexpected commit %s in patch stream", shortHash(hash))
			}
			patches[i] = files
			return nil
		})
		if err == nil {
			err = <-sent
		}
		if err != nil {
			err = w.patch.fail(err)
		}
		patchDone <- err
	}()

	trees := make([][]gitlog.RawChange, c.n)
	sent := w.tree.send(req.String())
	err := gitlog.ReadRaw(w.tree.out, sentinel, func(hash string, rc gitlog.RawChange) error {
		i, ok := index[hash]
		if !ok {
			return fmt.Errorf("unexpected commit %s in tree stream", shortHash(hash))
		}
		trees[i] = append(trees[i], rc)
		return nil
	})
	if err == nil {
		err = <-sent
	}
	if err != nil {
		err = w.tree.fail(err)
	}
	if perr := <-patchDone; err == nil {
		err = perr
	}
	if err != nil {
		return err
	}
	c.ops = make([][]fileOp, c.n)
	for i := range c.ops {
		if c.ops[i], err = w.combine(patches[i], trees[i]); err != nil {
			return fmt.Errorf("commit %s: %w", shortHash(w.raw[c.first+i].Hash), err)
		}
	}
	return nil
}

// combine merges the two streams of one commit. The patch stream has edits,
// renames and type changes; the raw stream has creations and deletions, of
// which the two ends of a rename are dropped.
func (w *worker) combine(files []gitlog.FileChange, tree []gitlog.RawChange) ([]fileOp, error) {
	var from, to map[string]bool
	for _, f := range files {
		if f.OldPath != f.NewPath && f.OldPath != "" && f.NewPath != "" {
			if from == nil {
				from, to = make(map[string]bool), make(map[string]bool)
			}
			from[f.OldPath], to[f.NewPath] = true, true
		}
	}
	var drops, edits, creates []fileOp
	var oids []string
	for _, rc := range tree {
		switch {
		case rc.Status == 'D' && !from[rc.Path]:
			drops = append(drops, fileOp{kind: opDrop, oldPath: rc.Path})
		case rc.Status == 'A' && !to[rc.Path]:
			if !gitlog.Regular(rc.NewMode) {
				creates = append(creates, fileOp{kind: opNonText, newPath: rc.Path})
				continue
			}
			creates = append(creates, fileOp{kind: opCreate, newPath: rc.Path, newOID: rc.NewOID})
			oids = append(oids, rc.NewOID)
		}
	}
	for _, f := range files {
		op := fileOp{kind: opEdit, oldPath: f.OldPath, newPath: f.NewPath, oldOID: f.OldOID, newOID: f.NewOID, edits: f.Edits}
		switch {
		case f.NewPath == "": // one half of a type change
			op.kind, op.edits = opDrop, nil
			drops = append(drops, op)
			continue
		case f.OldPath == "":
			op.kind, op.edits = opCreate, nil
			if f.Special {
				op.kind = opNonText
			} else {
				oids = append(oids, f.NewOID)
			}
			creates = append(creates, op)
			continue
		case f.Special:
			op.kind = opNonText
		case f.Binary:
			if err := w.binaryChange(&op); err != nil {
				return nil, err
			}
		}
		edits = append(edits, op)
	}
	infos, err := w.blobs.describe(oids)
	if err != nil {
		return nil, err
	}
	for i, k := 0, 0; i < len(creates); i++ {
		if creates[i].kind != opCreate {
			continue
		}
		if infos[k].binary {
			creates[i].kind = opNonText
		}
		creates[i].lines = infos[k].lines
		k++
	}
	return append(append(drops, edits...), creates...), nil
}

// binaryChange resolves a pair that git refused to diff as text.
func (w *worker) binaryChange(op *fileOp) error {
	info, err := w.blobs.describe([]string{op.oldOID, op.newOID})
	if err != nil {
		return err
	}
	switch {
	case info[1].binary:
		op.kind = opNonText
	case info[0].binary:
		op.kind, op.lines = opRewrite, info[1].lines
	default:
		// Both sides are text: an attribute that cannot be switched off (one in
		// $GIT_DIR/info/attributes, or any with Git before 2.41) declared the
		// path binary. Blobs compared by id have no path and no attributes.
		op.edits, err = w.blobDiff(op.oldOID, op.newOID)
	}
	return err
}

func (w *worker) blobDiff(oldOID, newOID string) ([]lineage.Edit, error) {
	out, err := w.g.output("diff", "--no-color", "--no-ext-diff", "--no-textconv", "--text", "-U0",
		"--inter-hunk-context=0", "--src-prefix=a/", "--dst-prefix=b/", "--full-index",
		"--diff-algorithm=myers", "--indent-heuristic", "--no-relative", oldOID, newOID)
	if err != nil {
		return nil, err
	}
	var edits []lineage.Edit
	err = gitlog.ReadPatches(bufio.NewReader(io.MultiReader(strings.NewReader("\x00blob\n"), bytes.NewReader(out))), "", func(_ string, files []gitlog.FileChange) error {
		for _, f := range files {
			edits = append(edits, f.Edits...)
		}
		return nil
	})
	return edits, err
}

func shortHash(h string) string {
	if len(h) > 8 {
		return h[:8]
	}
	return h
}
