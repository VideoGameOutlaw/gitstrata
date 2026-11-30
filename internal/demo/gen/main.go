package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/VideoGameOutlaw/gitstrata/internal/demo"
)

func main() {
	out := flag.String("out", "", "directory for the generated repository")
	seed := flag.Int64("seed", 20260101, "random seed")
	commits := flag.Int("commits", 360, "number of commits")
	flag.Parse()
	if *out == "" {
		fmt.Fprintln(os.Stderr, "gen-demo: -out is required")
		os.Exit(2)
	}
	if err := demo.Generate(*out, *seed, *commits); err != nil {
		fmt.Fprintln(os.Stderr, "gen-demo:", err)
		os.Exit(1)
	}
	fmt.Println(*out)
}
