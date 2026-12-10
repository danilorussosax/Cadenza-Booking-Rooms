package docsapi

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf16"
)

// iconExts sono le estensioni ammesse (ALLOWED_EXT della 1.x).
var iconExts = map[string]bool{".png": true, ".svg": true, ".webp": true, ".jpg": true, ".jpeg": true}

// excludedIcons non compaiono mai: logo3.png è il marchio predefinito,
// applicato comunque come ultimo ripiego.
var excludedIcons = map[string]bool{"logo3.png": true}

type appIcons struct {
	dir string
}

// icon è una voce della risposta.
type icon struct {
	Name  string `json:"name"`
	URL   string `json:"url"`
	Size  int64  `json:"size"`
	MTime string `json:"mtime"`
}

// list è GET /api/app-icons: le icone della cartella, lette a ogni
// richiesta (basta copiare un file per aggiungerne una).
func (a *appIcons) list(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "public, max-age=60")
	return sendJSON(w, r, map[string]any{"icons": a.icons()})
}

// icons replica listIcons della 1.x: nomi ordinati come Array.sort() di
// JavaScript (per unità UTF-16), esclusi i file nascosti, logo3.png, le
// estensioni non ammesse e ciò che non è un file (stat segue i symlink).
func (a *appIcons) icons() []icon {
	out := []icon{}
	if a.dir == "" {
		return out
	}
	entries, err := os.ReadDir(a.dir)
	if err != nil {
		return out
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	slices.SortFunc(names, compareUTF16)
	for _, name := range names {
		if strings.HasPrefix(name, ".") || excludedIcons[name] {
			continue
		}
		if !iconExts[strings.ToLower(filepath.Ext(name))] {
			continue
		}
		info, err := os.Stat(filepath.Join(a.dir, name))
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		out = append(out, icon{
			Name:  name,
			URL:   "/logo-app/" + name,
			Size:  info.Size(),
			MTime: info.ModTime().UTC().Truncate(time.Millisecond).Format("2006-01-02T15:04:05.000Z"),
		})
	}
	return out
}

// compareUTF16 confronta due stringhe per unità UTF-16, come il sort di
// default di JavaScript (diverso dall'ordine dei byte UTF-8 per i caratteri
// fuori dal piano di base rispetto a U+E000–U+FFFF).
func compareUTF16(a, b string) int {
	ua, ub := utf16.Encode([]rune(a)), utf16.Encode([]rune(b))
	for i := 0; i < len(ua) && i < len(ub); i++ {
		if ua[i] != ub[i] {
			return int(ua[i]) - int(ub[i])
		}
	}
	return len(ua) - len(ub)
}
