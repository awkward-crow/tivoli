# tivoli

![CI](https://github.com/awkward-crow/tivoli/actions/workflows/ci.yml/badge.svg)

A Go static site generator that produces a single-page carousel for showcasing
GitHub repos. Works on mobile and desktop. No npm, no framework.

**Demo:** [project-carousel.netlify.app](https://project-carousel.netlify.app/)

## what's here

```
cmd/tivoli/main.go                    command line and build steps
cmd/tivoli/config.go                  config.yaml types, parsing and validation
cmd/tivoli/load.go                    turning a config into a slide
cmd/tivoli/remote.go                  fetching upstream repos, path checks
cmd/tivoli/site.go                    writing the output directory
cmd/tivoli/templates/index.html.tmpl  page template
cmd/tivoli/static/style.css           CSS scroll-snap carousel
cmd/tivoli/static/carousel.js         nav arrows, dots, keyboard
```

## adding a repo to the carousel

Create a directory under `repos/`:

```
repos/myproject/
  config.yaml       required
  description.md    optional long description, in GitHub-flavoured Markdown
  image.webp        required background image (see paths below)
```

### config.yaml

```yaml
title:
  text: My Project
  fg: 0xffffff        # optional — default white
  font: georgia       # optional — georgia, times, helvetica, arial, or any CSS font
  style: italic       # optional — CSS font-style
  size: large         # optional — small / medium / large / xlarge or any CSS value

short:
  text: One-liner shown on the slide.
  fg: 0xffffff        # optional — inherits title fg
  font: times         # optional — inherits title font
  style: italic       # optional — CSS font-style
  size: medium        # optional — same keywords as title size

image:
  path: ./image.webp  # or plain string form: image: ./image.webp
  size: cover         # optional — cover (default), contain, or any CSS value
  position: center    # optional — any CSS background-position value

url: https://github.com/you/myproject
order: 1              # optional — lower = earlier; unset repos sort last then alphabetically
theme: dark           # optional — dark (default) or light; controls arrow/dot contrast

description:
  text: ./description.md   # optional — Markdown file shown below the slide
  fg: 0x222222             # required with text
  bg: 0xf0f0f2             # required with text
```

Colors use `0xRRGGBB` or `0xRRGGBBAA` notation (no quotes needed). `#RRGGBB` also
works but requires quotes in YAML since `#` starts a comment.

### paths

`image` and `description.text` are resolved relative to the directory that
holds `config.yaml` (`repos/myproject/` here, `.tivoli/` for upstream repos).
In a local config they can also be absolute, or point outside the directory:

```yaml
image: ./image.webp                     # next to config.yaml
image: ../shared/banner.png             # elsewhere in repos/
image: /home/you/pictures/project.jpg   # absolute
```

The image must be a `.png`, `.jpg`, `.jpeg`, `.gif`, `.webp` or `.svg` file.
If `image` is not set, or the file does not exist, the first image file in the
config directory (alphabetically) is used; with no image at all the repo is
skipped. If the description file cannot be read, a warning is printed and the
slide has no description.

## upstream repos

A repo on another site can advertise its own slide by adding a `.tivoli/`
config directory to its root:

```
.tivoli/
  config.yaml       full slide config (same format as above)
  description.md    optional — path is relative to .tivoli/
  image.webp        required background image (see paths above)
```

To include such a repo in your carousel, add a stub entry under `repos/` with
only `url` set (no `title`):

```
repos/myproject/
  config.yaml       stub — url only
```

```yaml
url: https://github.com/you/myproject
order: 2            # optional — overrides the upstream order
```

Tivoli does a shallow sparse clone of the upstream repo, reads
`.tivoli/config.yaml`, and uses it as the full slide config. The `url` in the
stub is always authoritative; `order` in the stub overrides the upstream value
if set.

Paths in an upstream config are more restricted, since the config comes from
someone else's repo:

- they must be relative; absolute paths are rejected
- they may leave `.tivoli/` (e.g. `../docs/summary.md`; tivoli adds that
  directory to the sparse checkout) but must stay inside the repo, and not
  inside `.git/`
- symlinks must also resolve to a file inside the repo

A config that breaks these rules is skipped with a warning. Raw HTML in an
upstream `description.md` is dropped (Markdown formatting still works), and
font, colour, style and size values must each be a single CSS value.

## build and run

From inside this repo:

```sh
go run ./cmd/tivoli
```

Or build and install the binary once, then run it from anywhere:

```sh
go install ./cmd/tivoli   # installs to ~/go/bin/tivoli by default
tivoli -repos ~/my-site/repos -out ~/my-site/site
```

The directories default to `repos/` and `site/` relative to the working directory if no
flags are given. Output goes to the `site/` directory.

The page title defaults to "Projects"; set it with `-title`:

```sh
tivoli -title "My projects"
```

Images in `site/img/` that no repo uses any more (e.g. after removing or
renaming a repo) are listed after each build but left in place. Add `-prune` to
delete them:

```sh
tivoli -prune
```

Preview locally:

```sh
python3 -m http.server 8080 --directory site
```

## deploy

Upload the `site/` directory to any static host — Netlify, GitHub Pages, Vercel etc.

## name

tivoli is not affiliated with [Tivoli Gardens](https://www.tivoli.dk) in Copenhagen.

## acknowledgements

This project was written with the help of
[Claude Code](https://claude.com/claude-code).
