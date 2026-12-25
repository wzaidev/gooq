// schemagen converts the two repositories' protobuf source declarations into
// auditable Go wire schemas. It deliberately rejects unsupported declarations.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

type field struct {
	Name        string `json:"name"`
	Number      int    `json:"number"`
	Type        string `json:"type"`
	Marker      string `json:"marker"`
	Nullable    bool   `json:"nullable,omitempty"`
	Packed      bool   `json:"packed,omitempty"`
	IntegerType string `json:"integerType,omitempty"`
	MapKey      string `json:"mapKey,omitempty"`
	MapValue    string `json:"mapValue,omitempty"`
}

type typeParam struct {
	Name    string `json:"name"`
	Default string `json:"default,omitempty"`
}

type message struct {
	Name       string            `json:"name"`
	Source     string            `json:"source"`
	Language   string            `json:"language"`
	Package    string            `json:"package,omitempty"`
	Fields     []field           `json:"fields"`
	TypeParams []typeParam       `json:"typeParameters,omitempty"`
	Scope      []string          `json:"-"`
	Imports    map[string]string `json:"-"`
	Wildcards  []string          `json:"-"`
}

type sourceInventory struct {
	Source   string `json:"source"`
	Language string `json:"language"`
	Messages int    `json:"messages"`
	Fields   int    `json:"fields"`
}

type inventory struct {
	Sources  []string          `json:"sources"`
	Files    []sourceInventory `json:"files"`
	Messages []message         `json:"messages"`
	Fields   int               `json:"fields"`
}

type sourceParser func(src, source string) ([]message, error)

func main() {
	var tsDir, ktDir, out, manifest string
	flag.StringVar(&tsDir, "ts", "", "SnowLuma proto-defs source directory")
	flag.StringVar(&ktDir, "kt", "", "Acidify protobuf source directory")
	flag.StringVar(&out, "out", "", "Go output directory")
	flag.StringVar(&manifest, "manifest", "", "JSON inventory output")
	flag.Parse()
	if tsDir == "" && ktDir == "" {
		fatal("at least one source directory is required")
	}

	var all []message
	var sources []string
	var files []sourceInventory
	for _, job := range []struct {
		dir    string
		lang   string
		ext    string
		parser sourceParser
	}{
		{tsDir, "ts", ".ts", parseTS},
		{ktDir, "kt", ".kt", parseKT},
	} {
		if job.dir == "" {
			continue
		}
		err := filepath.Walk(job.dir, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if info.IsDir() || filepath.Ext(path) != job.ext {
				return nil
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(job.dir, path)
			if err != nil {
				return err
			}
			source := filepath.ToSlash(rel)
			messages, err := job.parser(string(b), source)
			if err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			fieldCount := 0
			for _, m := range messages {
				fieldCount += len(m.Fields)
			}
			sources = append(sources, job.lang+":"+source)
			files = append(files, sourceInventory{
				Source: source, Language: job.lang, Messages: len(messages), Fields: fieldCount,
			})
			all = append(all, messages...)
			return nil
		})
		if err != nil {
			fatal(err)
		}
	}

	if len(sources) == 0 {
		fatal("no TypeScript or Kotlin source files found")
	}
	if len(all) == 0 {
		fatal("no protobuf messages found; refusing to generate an empty schema set")
	}
	generated, err := render(all)
	if err != nil {
		fatal(err)
	}
	if out != "" {
		if err := writeGenerated(out, generated); err != nil {
			fatal(err)
		}
	}

	fieldCount := 0
	for _, m := range all {
		fieldCount += len(m.Fields)
	}
	sort.Strings(sources)
	sort.Slice(files, func(i, j int) bool {
		if files[i].Language != files[j].Language {
			return files[i].Language < files[j].Language
		}
		return files[i].Source < files[j].Source
	})
	if manifest != "" {
		b, err := json.MarshalIndent(inventory{
			Sources: sources, Files: files, Messages: all, Fields: fieldCount,
		}, "", "  ")
		if err != nil {
			fatal(err)
		}
		b = append(b, '\n')
		if err := os.MkdirAll(filepath.Dir(manifest), 0o755); err != nil {
			fatal(err)
		}
		if err := os.WriteFile(manifest, b, 0o644); err != nil {
			fatal(err)
		}
	}
	fmt.Printf("schemagen: %d messages, %d fields, %d source files\n", len(all), fieldCount, len(sources))
}

func fatal(v ...any) {
	fmt.Fprintln(os.Stderr, v...)
	os.Exit(1)
}
