package icons

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"

	"github.com/a-h/templ"
)

// spriteIcons are the icons Use can draw from the page's Sprite: the ones
// repeated on every row of long lists (the transactions' menus), where
// inlining each path again and again weighs on the page.
var spriteIcons = map[string]func(string, ...*templ.Attributes) templ.Component{
	"check":         Check,
	"check-check":   CheckCheck,
	"copy":          Copy,
	"external-link": ExternalLink,
	"gift":          Gift,
	"link":          Link,
	"merge":         Merge,
	"pencil":        Pencil,
	"repeat":        Repeat,
	"rotate-ccw":    RotateCcw,
	"transfer":      Transfer,
	"trash":         Trash,
	"unlink":        Unlink,
}

var (
	spriteOnce sync.Once
	spriteHTML string
)

// Sprite holds spriteIcons as <symbol>s for Use to point at. It's in the
// layout (layouts.Main), once per page.
func Sprite() templ.Component {
	spriteOnce.Do(func() { spriteHTML = buildSprite() })
	return templ.Raw(spriteHTML)
}

// buildSprite renders each icon and turns its <svg> into a <symbol> keeping
// the viewBox and the stroke/fill attributes, which its paths inherit.
func buildSprite() string {
	names := make([]string, 0, len(spriteIcons))
	for n := range spriteIcons {
		names = append(names, n)
	}
	sort.Strings(names)

	var b strings.Builder
	b.WriteString(`<svg aria-hidden="true" width="0" height="0" style="position:absolute;overflow:hidden">`)
	for _, n := range names {
		var buf bytes.Buffer
		if err := spriteIcons[n]("24").Render(context.Background(), &buf); err != nil {
			panic(fmt.Sprintf("icons: render %s: %v", n, err))
		}
		s := buf.String()
		const open = `<svg width="24" height="24"`
		if !strings.HasPrefix(s, open) || !strings.HasSuffix(s, "</svg>") {
			panic("icons: unexpected markup for sprite icon " + n)
		}
		b.WriteString(`<symbol id="icon-` + n + `"`)
		b.WriteString(strings.TrimSuffix(strings.TrimPrefix(s, open), "</svg>"))
		b.WriteString(`</symbol>`)
	}
	b.WriteString(`</svg>`)
	return b.String()
}

// Use draws the sprite icon name (a spriteIcons key) at size, from the page's
// Sprite: a few bytes instead of the icon's paths.
func Use(name, size string) templ.Component {
	if _, ok := spriteIcons[name]; !ok {
		panic("icons: no sprite icon " + name)
	}
	return templ.ComponentFunc(func(_ context.Context, w io.Writer) error {
		_, err := io.WriteString(w, `<svg width="`+size+`" height="`+size+`" aria-hidden="true"><use href="#icon-`+name+`"></use></svg>`)
		return err
	})
}
