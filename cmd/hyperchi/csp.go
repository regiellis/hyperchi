package main

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/tdewolff/parse/v2"
	htmllex "github.com/tdewolff/parse/v2/html"
)

func cspCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "csp", Short: "Check templates for strict Content Security Policy compatibility"}
	cmd.AddCommand(&cobra.Command{Use: "check [templates-directory]", Short: "Report incompatible markup with file and line numbers", Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "templates"
			if len(args) > 0 {
				dir = args[0]
			}
			count := 0
			err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if !entry.Type().IsRegular() {
					return nil
				}
				switch strings.ToLower(filepath.Ext(path)) {
				case ".html", ".htm", ".tmpl", ".gohtml":
				default:
					return nil
				}
				data, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				var writeErr error
				parseErr := checkTemplate(data, func(line int, attr, reason string) {
					count++
					if writeErr == nil {
						_, writeErr = fmt.Fprintf(cmd.OutOrStdout(), "%s:%d: %s — %s\n", path, line, attr, reason)
					}
				})
				return errors.Join(parseErr, writeErr)
			})
			if err != nil {
				return err
			}
			if count > 0 {
				return fmt.Errorf("%d strict CSP compatibility findings", count)
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), "No strict-CSP findings in the checked HTML patterns.")
			return err
		}})
	return cmd
}

func checkTemplate(data []byte, report func(int, string, string)) error {
	input := parse.NewInputBytes(data)
	lexer := htmllex.NewTemplateLexer(input, htmllex.GoTemplate)
	line, offset, tagLine := 1, 0, 1
	var tag, scriptType string
	var external bool
	for {
		kind, raw := lexer.Next()
		if kind == htmllex.ErrorToken {
			if errors.Is(lexer.Err(), io.EOF) {
				return nil
			}
			return lexer.Err()
		}
		start := input.Offset() - len(raw)
		line += bytes.Count(data[offset:start], []byte("\n"))
		offset = start
		switch kind {
		case htmllex.StartTagToken:
			tag, tagLine, external, scriptType = strings.ToLower(string(lexer.Text())), line, false, ""
			if tag == "style" {
				report(line, "<style>", "move inline styles into a stylesheet")
			}
		case htmllex.AttributeToken:
			attrLine := line + bytes.Count(raw[:len(raw)-len(bytes.TrimLeft(raw, " \r\t\n\f"))], []byte("\n"))
			name := strings.ToLower(string(lexer.AttrKey()))
			value := strings.TrimSpace(html.UnescapeString(strings.Trim(string(lexer.AttrVal()), "'\"")))
			if name == "src" && value != "" {
				external = true
				if tag == "script" && !lexer.HasTemplate() {
					src, err := url.Parse(value)
					if err != nil || src.IsAbs() || src.Host != "" {
						report(attrLine, name, "use a same-origin script URL for the strict preset")
					}
				}
			}
			if name == "type" {
				scriptType = strings.ToLower(value)
			}
			if reason := incompatibleAttribute(name, value); reason != "" {
				report(attrLine, name, reason)
			}
		case htmllex.StartTagCloseToken, htmllex.StartTagVoidToken:
			if tag == "script" && !external && (scriptType == "" || scriptType == "module" || strings.Contains(scriptType, "javascript") || strings.Contains(scriptType, "ecmascript")) {
				report(tagLine, "<script>", "load executable code from an external script")
			}
		}
	}
}

func incompatibleAttribute(name, value string) string {
	attr := name
	if strings.HasPrefix(name, "data-hx-") {
		attr = strings.TrimPrefix(name, "data-")
	}
	base, _, _ := strings.Cut(attr, ":")
	v := strings.ToLower(strings.TrimSpace(value))
	switch {
	case strings.HasPrefix(attr, "hc-"), strings.HasPrefix(attr, "@"), strings.HasPrefix(attr, ":"), strings.HasPrefix(attr, "hx-on"), strings.HasPrefix(name, "on"):
		return "move the interaction to an external script"
	case base == "hx-trigger" && strings.Contains(v, "["):
		return "move the event filter to an external listener"
	case strings.HasPrefix(base, "hx-") && (strings.HasPrefix(v, "js:") || strings.HasPrefix(v, "javascript:")):
		return "use a literal value or compute it in an external script"
	case name == "style":
		return "use a class from a stylesheet"
	case (name == "href" || name == "src" || name == "action" || name == "formaction") && strings.HasPrefix(v, "javascript:"):
		return "use an ordinary URL and an external event listener"
	}
	return ""
}
