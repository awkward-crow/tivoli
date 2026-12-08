package main

import (
	"fmt"
	"html/template"
	"os"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"
)

// ── Color ────────────────────────────────────────────────────────────────────

// Color unmarshals from YAML as either a bare 0xRRGGBB[AA] integer literal
// (no quotes needed) or any CSS color string.  0x notation is converted to
// the #RRGGBB[AA] form expected by CSS.  Other strings are passed through;
// validateConfig checks them with cssValueOK.
type Color string

func (c *Color) UnmarshalYAML(value *yaml.Node) error {
	raw := value.Value
	if strings.HasPrefix(raw, "0x") || strings.HasPrefix(raw, "0X") {
		hex := raw[2:]
		if !isHex(hex) || (len(hex) != 6 && len(hex) != 8) {
			return fmt.Errorf("line %d: color %q: want 0xRRGGBB or 0xRRGGBBAA", value.Line, raw)
		}
		*c = Color("#" + hex)
	} else {
		*c = Color(raw)
	}
	return nil
}

func isHex(s string) bool {
	for _, c := range s {
		if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
			return false
		}
	}
	return true
}

// ── Config types (YAML) ──────────────────────────────────────────────────────

// textCfg configures a line of slide text: the title or the short text.
type textCfg struct {
	Text  string `yaml:"text"`
	Font  string `yaml:"font"`  // short name (georgia, times, …) or any CSS font-family
	Style string `yaml:"style"` // CSS font-style, e.g. "italic"
	FG    Color  `yaml:"fg"`
	Size  string `yaml:"size"` // keyword (small/medium/large/xlarge) or any CSS value
}

// textStyle is the resolved styling of a textCfg.
type textStyle struct {
	Font, FontStyle, FG, Size string
}

// resolve fills in unset fields from d and expands font and size keywords.
func (c textCfg) resolve(d textStyle) textStyle {
	return textStyle{
		Font:      resolveFont(c.Font, d.Font),
		FontStyle: orStr(c.Style, d.FontStyle),
		FG:        orStr(string(c.FG), d.FG),
		Size:      resolveSize(c.Size, d.Size),
	}
}

// css returns the inline style for the text's element.  Values from config
// have been checked with cssValueOK.
func (s textStyle) css() template.CSS {
	return template.CSS(fmt.Sprintf("font-family: %s; font-style: %s; color: %s; font-size: %s",
		s.Font, s.FontStyle, s.FG, s.Size))
}

type descCfg struct {
	Text string `yaml:"text"` // path to .md file (optional)
	FG   Color  `yaml:"fg"`   // required when text is set
	BG   Color  `yaml:"bg"`   // required when text is set
}

// imageCfg accepts either a plain path string or a mapping with path/size/position.
//
//	image: ./foo.webp                     # plain string
//	image:
//	  path: ./foo.webp
//	  size: contain                       # any CSS background-size value
//	  position: top center               # any CSS background-position value
type imageCfg struct {
	Path     string // resolved source path
	Size     string // CSS background-size, default "cover"
	Position string // CSS background-position, default "center"
}

func (ic *imageCfg) UnmarshalYAML(value *yaml.Node) error {
	if value.Tag == "!!str" {
		ic.Path = strings.TrimSpace(value.Value)
		return nil
	}
	var m struct {
		Path     string `yaml:"path"`
		Size     string `yaml:"size"`
		Position string `yaml:"position"`
	}
	if err := value.Decode(&m); err != nil {
		return err
	}
	ic.Path = strings.TrimSpace(m.Path)
	ic.Size = m.Size
	ic.Position = m.Position
	return nil
}

type rawConfig struct {
	Title textCfg  `yaml:"title"`
	Short textCfg  `yaml:"short"`
	Image imageCfg `yaml:"image"`
	Desc  descCfg  `yaml:"description"`
	URL   string   `yaml:"url"`
	Order *int     `yaml:"order"` // nil when not set; 0 is a valid order
	Theme string   `yaml:"theme"` // "light" or "dark" (default "dark")
}

// ── Reading and validation ───────────────────────────────────────────────────

// readConfig reads and parses a config.yaml file.
func readConfig(path string) (rawConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return rawConfig{}, fmt.Errorf("reading config.yaml: %w", err)
	}
	var cfg rawConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return rawConfig{}, fmt.Errorf("parsing config.yaml: %w", err)
	}
	return cfg, nil
}

// validateConfig checks required fields, and that every value spliced into
// an inline style is a single CSS value, so a config can't add properties or
// load resources.
func validateConfig(cfg rawConfig) error {
	if cfg.Title.Text == "" {
		return fmt.Errorf("config.yaml: title.text is required")
	}
	if cfg.URL == "" {
		return fmt.Errorf("config.yaml: url is required")
	}
	if strings.TrimSpace(cfg.Desc.Text) != "" && (cfg.Desc.FG == "" || cfg.Desc.BG == "") {
		return fmt.Errorf("config.yaml: description.fg and description.bg are required with description.text")
	}
	cssFields := []struct{ field, value string }{
		{"description.fg", string(cfg.Desc.FG)},
		{"description.bg", string(cfg.Desc.BG)},
	}
	for _, t := range []struct {
		name string
		cfg  textCfg
	}{{"title", cfg.Title}, {"short", cfg.Short}} {
		cssFields = append(cssFields, []struct{ field, value string }{
			{t.name + ".font", t.cfg.Font},
			{t.name + ".style", t.cfg.Style},
			{t.name + ".fg", string(t.cfg.FG)},
			{t.name + ".size", t.cfg.Size},
		}...)
	}
	for _, v := range cssFields {
		if !cssValueOK(v.value) {
			return fmt.Errorf("config.yaml: %s: invalid CSS value %q", v.field, v.value)
		}
	}
	return nil
}

// ── Style helpers ────────────────────────────────────────────────────────────

var fontStack = map[string]string{
	"georgia":   `Georgia, "Times New Roman", serif`,
	"times":     `Times, "Times New Roman", serif`,
	"helvetica": `Helvetica, Arial, sans-serif`,
	"arial":     `Arial, Helvetica, sans-serif`,
	"verdana":   `Verdana, Geneva, sans-serif`,
	"courier":   `"Courier New", Courier, monospace`,
}

var sizeKeywords = map[string]string{
	"small":  "clamp(1.8rem, 4vw, 3rem)",
	"medium": "clamp(2.5rem, 6vw, 4.5rem)",
	"large":  "clamp(3.5rem, 10vw, 7rem)",
	"xlarge": "clamp(4.5rem, 13vw, 9rem)",
}

// resolveFont maps short names (georgia, times, …) to full CSS font stacks.
func resolveFont(name, fallback string) string {
	if name == "" {
		return fallback
	}
	if fam, ok := fontStack[strings.ToLower(strings.TrimSpace(name))]; ok {
		return fam
	}
	return name
}

// resolveSize maps size keywords to clamp() values; passes CSS values through.
func resolveSize(s, fallback string) string {
	if s == "" {
		return fallback
	}
	if mapped, ok := sizeKeywords[strings.ToLower(strings.TrimSpace(s))]; ok {
		return mapped
	}
	return s
}

func orStr(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

// cssValueOK reports whether s can be spliced into an inline style as a
// single property value: no declaration separators, braces, escapes,
// comments or resource-loading functions.
func cssValueOK(s string) bool {
	for _, c := range s {
		if unicode.IsLetter(c) || unicode.IsDigit(c) || strings.ContainsRune(" #,.%()-+*/\"'_", c) {
			continue
		}
		return false
	}
	l := strings.ToLower(s)
	for _, bad := range []string{"/*", "url(", "image(", "image-set(", "src(", "expression("} {
		if strings.Contains(l, bad) {
			return false
		}
	}
	return true
}
