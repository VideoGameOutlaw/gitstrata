package analyze

import (
	"path"
	"strings"
)

var extLanguages = map[string]string{
	".go":       "Go",
	".py":       "Python",
	".pyi":      "Python",
	".js":       "JavaScript",
	".mjs":      "JavaScript",
	".cjs":      "JavaScript",
	".ts":       "TypeScript",
	".tsx":      "TypeScript",
	".jsx":      "JavaScript",
	".rs":       "Rust",
	".c":        "C",
	".h":        "C",
	".cc":       "C++",
	".cpp":      "C++",
	".cxx":      "C++",
	".hpp":      "C++",
	".java":     "Java",
	".kt":       "Kotlin",
	".kts":      "Kotlin",
	".rb":       "Ruby",
	".php":      "PHP",
	".cs":       "C#",
	".swift":    "Swift",
	".sh":       "Shell",
	".bash":     "Shell",
	".zsh":      "Shell",
	".fish":     "Shell",
	".css":      "CSS",
	".scss":     "CSS",
	".sass":     "CSS",
	".less":     "CSS",
	".html":     "HTML",
	".htm":      "HTML",
	".md":       "Markdown",
	".markdown": "Markdown",
	".json":     "JSON",
	".yml":      "YAML",
	".yaml":     "YAML",
	".toml":     "TOML",
	".sql":      "SQL",
	".ex":       "Elixir",
	".exs":      "Elixir",
	".hs":       "Haskell",
	".lua":      "Lua",
	".pl":       "Perl",
	".pm":       "Perl",
	".r":        "R",
	".scala":    "Scala",
	".zig":      "Zig",
	".nix":      "Nix",
	".vue":      "Vue",
	".svelte":   "Svelte",
	".dart":     "Dart",
	".clj":      "Clojure",
	".cljs":     "Clojure",
	".erl":      "Erlang",
	".fs":       "F#",
	".ml":       "OCaml",
	".mli":      "OCaml",
	".proto":    "Protobuf",
	".graphql":  "GraphQL",
	".tf":       "Terraform",
	".s":        "Assembly",
	".asm":      "Assembly",
}

var baseLanguages = map[string]string{
	"makefile":       "Make",
	"gnumakefile":    "Make",
	"dockerfile":     "Docker",
	"cmakelists.txt": "CMake",
	"cargo.toml":     "TOML",
	"go.mod":         "Go",
	"go.sum":         "Go",
	"justfile":       "Make",
	".gitignore":     "Config",
}

// LanguageFor maps a repository path to a display language.
func LanguageFor(p string) string {
	base := strings.ToLower(path.Base(p))
	if v, ok := baseLanguages[base]; ok {
		return v
	}
	ext := strings.ToLower(path.Ext(p))
	if v, ok := extLanguages[ext]; ok {
		return v
	}
	if ext == "" {
		return "Other"
	}
	return "Other"
}

// DirectoryFor groups a path by its first directory component.
func DirectoryFor(p string) string {
	p = strings.TrimPrefix(p, "./")
	if i := strings.IndexByte(p, '/'); i >= 0 {
		return p[:i] + "/"
	}
	return "."
}
