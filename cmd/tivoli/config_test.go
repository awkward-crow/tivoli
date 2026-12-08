package main

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestColorUnmarshal(t *testing.T) {
	cases := []struct {
		input string
		want  Color
	}{
		{"color: 0xffffff", "#ffffff"},
		{"color: 0xFF0000", "#FF0000"},
		{"color: 0xAABBCCDD", "#AABBCCDD"},
		{`color: "#ff0000"`, "#ff0000"},
		{"color: red", "red"},
	}
	for _, c := range cases {
		var s struct {
			Color Color `yaml:"color"`
		}
		if err := yaml.Unmarshal([]byte(c.input), &s); err != nil {
			t.Fatalf("%q: %v", c.input, err)
		}
		if s.Color != c.want {
			t.Errorf("%q: got %q, want %q", c.input, s.Color, c.want)
		}
	}
}

func TestColorUnmarshalBadHex(t *testing.T) {
	for _, in := range []string{"color: 0xfffff", "color: 0xfffffff", "color: 0xgggggg", "color: 0x"} {
		var s struct {
			Color Color `yaml:"color"`
		}
		if err := yaml.Unmarshal([]byte(in), &s); err == nil {
			t.Errorf("%q: no error, got %q", in, s.Color)
		}
	}
}

func TestValidateConfigDescColors(t *testing.T) {
	base := rawConfig{Title: textCfg{Text: "t"}, URL: "https://example.com"}

	if err := validateConfig(base); err != nil {
		t.Errorf("no description: %v", err)
	}
	withText := base
	withText.Desc.Text = "./d.md"
	if err := validateConfig(withText); err == nil {
		t.Errorf("description.text without fg/bg: no error")
	}
	withText.Desc.FG, withText.Desc.BG = "#000000", "#ffffff"
	if err := validateConfig(withText); err != nil {
		t.Errorf("description with colours: %v", err)
	}
}

func TestImageCfgPlainString(t *testing.T) {
	var s struct {
		Image imageCfg `yaml:"image"`
	}
	if err := yaml.Unmarshal([]byte("image: ./screenshot.webp"), &s); err != nil {
		t.Fatal(err)
	}
	if s.Image.Path != "./screenshot.webp" {
		t.Errorf("path: got %q", s.Image.Path)
	}
	if s.Image.Size != "" || s.Image.Position != "" {
		t.Errorf("unexpected size/position: %q %q", s.Image.Size, s.Image.Position)
	}
}

func TestImageCfgMapping(t *testing.T) {
	input := "image:\n  path: ./screenshot.webp\n  size: contain\n  position: top center"
	var s struct {
		Image imageCfg `yaml:"image"`
	}
	if err := yaml.Unmarshal([]byte(input), &s); err != nil {
		t.Fatal(err)
	}
	if s.Image.Path != "./screenshot.webp" {
		t.Errorf("path: got %q", s.Image.Path)
	}
	if s.Image.Size != "contain" {
		t.Errorf("size: got %q", s.Image.Size)
	}
	if s.Image.Position != "top center" {
		t.Errorf("position: got %q", s.Image.Position)
	}
}

func TestTextCfgResolve(t *testing.T) {
	def := textStyle{Font: "serif", FontStyle: "normal", FG: "#fff", Size: "1rem"}

	if got := (textCfg{}).resolve(def); got != def {
		t.Errorf("empty config: got %+v, want defaults %+v", got, def)
	}

	got := textCfg{Font: "courier", Style: "italic", FG: "#123456", Size: "large"}.resolve(def)
	want := textStyle{
		Font:      fontStack["courier"],
		FontStyle: "italic",
		FG:        "#123456",
		Size:      sizeKeywords["large"],
	}
	if got != want {
		t.Errorf("set config: got %+v, want %+v", got, want)
	}

	css := string(want.css())
	for _, part := range []string{"font-family: " + want.Font, "font-style: italic", "color: #123456", "font-size: " + want.Size} {
		if !strings.Contains(css, part) {
			t.Errorf("css() %q missing %q", css, part)
		}
	}
}

func TestResolveFont(t *testing.T) {
	cases := []struct {
		name, fallback, want string
	}{
		{"georgia", "", `Georgia, "Times New Roman", serif`},
		{"times", "", `Times, "Times New Roman", serif`},
		{"GEORGIA", "", `Georgia, "Times New Roman", serif`},
		{"", "my-fallback", "my-fallback"},
		{"unknown-font", "", "unknown-font"},
	}
	for _, c := range cases {
		got := resolveFont(c.name, c.fallback)
		if got != c.want {
			t.Errorf("resolveFont(%q, %q): got %q, want %q", c.name, c.fallback, got, c.want)
		}
	}
}

func TestResolveSize(t *testing.T) {
	cases := []struct {
		size, fallback, want string
	}{
		{"small", "", "clamp(1.8rem, 4vw, 3rem)"},
		{"medium", "", "clamp(2.5rem, 6vw, 4.5rem)"},
		{"large", "", "clamp(3.5rem, 10vw, 7rem)"},
		{"xlarge", "", "clamp(4.5rem, 13vw, 9rem)"},
		{"LARGE", "", "clamp(3.5rem, 10vw, 7rem)"},
		{"", "my-fallback", "my-fallback"},
		{"2rem", "", "2rem"},
	}
	for _, c := range cases {
		got := resolveSize(c.size, c.fallback)
		if got != c.want {
			t.Errorf("resolveSize(%q, %q): got %q, want %q", c.size, c.fallback, got, c.want)
		}
	}
}

func TestCSSValueOK(t *testing.T) {
	good := []string{"", "#ffffff", "rgb(10, 20, 30)", "italic", "clamp(1rem, 2vw + 1px, 3rem)",
		`"Times New Roman", serif`, "Noto Sans JP"}
	bad := []string{"red; position: fixed", "red}", "u\\72l(x)", "url(https://x)", "URL(x)",
		"red /* x */", "<b>", "image-set(\"a.png\" 1x)"}
	for _, s := range good {
		if !cssValueOK(s) {
			t.Errorf("cssValueOK(%q) = false, want true", s)
		}
	}
	for _, s := range bad {
		if cssValueOK(s) {
			t.Errorf("cssValueOK(%q) = true, want false", s)
		}
	}
}
