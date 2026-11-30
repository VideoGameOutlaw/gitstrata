package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/VideoGameOutlaw/gitstrata/internal/analyze"
	"github.com/VideoGameOutlaw/gitstrata/internal/ansisvg"
	"github.com/VideoGameOutlaw/gitstrata/internal/render"
)

func main() {
	repo := flag.String("repo", "", "path to the generated repository")
	out := flag.String("out", "docs", "directory for the images")
	flag.Parse()
	if *repo == "" {
		fmt.Fprintln(os.Stderr, "docsgen: -repo is required")
		os.Exit(2)
	}
	res, err := analyze.Run(*repo, analyze.Options{By: "period", Interval: "auto"})
	if err != nil {
		fmt.Fprintln(os.Stderr, "docsgen:", err)
		os.Exit(1)
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "docsgen:", err)
		os.Exit(1)
	}
	for _, item := range []struct {
		name  string
		theme string
	}{
		{"hero.svg", "field"},
		{"night.svg", "night"},
	} {
		svg, err := render.SVG(res, item.theme, false)
		if err != nil {
			fmt.Fprintln(os.Stderr, "docsgen:", err)
			os.Exit(1)
		}
		if err := os.WriteFile(filepath.Join(*out, item.name), []byte(svg), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "docsgen:", err)
			os.Exit(1)
		}
	}
	terminal, err := render.Terminal(res, "night", 114, true)
	if err != nil {
		fmt.Fprintln(os.Stderr, "docsgen:", err)
		os.Exit(1)
	}
	termSVG := ansisvg.Render(terminal, ansisvg.Options{Title: "gitstrata · terminal · " + res.Repo.Name})
	if err := os.WriteFile(filepath.Join(*out, "terminal.svg"), []byte(termSVG), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "docsgen:", err)
		os.Exit(1)
	}
	fmt.Printf("wrote %s and terminal.svg for %d commits, %d layers, %d lines\n", *out, len(res.Commits), len(res.Layers), res.Stats.TotalSurviving)
}
