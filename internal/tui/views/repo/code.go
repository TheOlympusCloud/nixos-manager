package repo

import (
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// code is hand-written Nix: the files, and the open ones, which the user's own
// editor changes. It is kept when another view opens.
type code struct {
	*app.App
	route     string // the file the route named last
	following bool   // the route or the open file is about to change
	view      listing

	// the tree
	open     map[string]bool // the unfolded folders
	selected string
	folder   string // where a new file goes: the selected folder, or the selected file's
	deleted  string // a file git deleted, whose changes are on the page
	gone     app.Res[[]app.DiffFile]
}

func (v *code) Draw(d *ui.Doc) {
	v.follow()
	wide := split(d)
	tree := func(d *ui.Doc) {
		d.Frame(ui.Frame{Title: "Files", H: height(d, wide)}, func(d *ui.Doc) { v.tree(d, wide) })
	}
	page := func(d *ui.Doc) {
		if len(v.Files) == 0 && v.deleted == "" {
			v.welcome(d)
			return
		}
		d.Frame(ui.Frame{Kind: ui.Square, H: height(d, wide)}, v.page)
	}
	if !wide {
		tree(d)
		page(d)
		return
	}
	d.Columns(0, ui.Col{W: 36, Draw: tree}, ui.Col{Share: 1, Draw: page})
}

// follow keeps the route and the file on the page the same: a link opens its
// file, and picking another one here changes the route.
func (v *code) follow() {
	path := routePath(v.Route)
	switch {
	case v.following: // drawn again before that was done
	case path != v.route:
		v.route = path
		if path == "" || path == v.Active {
			return
		}
		v.following = true
		v.Later(func() {
			if v.OpenFile(path) != nil {
				v.deleted = ""
				v.GoTo("edit-file")
			}
			v.following = false
		})
	case path != v.Active:
		v.route, v.following = v.Active, true
		route := "code"
		if v.Active != "" {
			route = app.CodeLink(v.Active)
		}
		v.Later(func() {
			if v.Current() == v {
				v.Replace(route)
			}
			v.following = false
		})
	}
}

func (v *code) welcome(d *ui.Doc) {
	d.Title("Code", "Hand-written Nix for everything the visual editors do not cover. Open a file from the tree.")
	d.Hang(ui.Paint(ui.Accent, "‣"), ui.Strong("e"), " opens the file on the page in your own editor ($EDITOR) and saves it when that closes · ", ui.Strong("Shift+Alt+F"), " formats it with nixfmt")
	d.Flow(ui.Paint(ui.Accent, "‣"), "Then review, check and commit it:", ui.Link("Changes", func() { v.Open("changes") }))
}

const goneTab = "\x00deleted"

// page has the open files, and one of them.
func (v *code) page(d *ui.Doc) {
	bases := map[string]int{}
	for _, f := range v.Files {
		bases[logic.Base(f.Path)]++
	}
	var tabs []ui.Tab
	for _, f := range v.Files {
		label := logic.Base(f.Path)
		if bases[label] > 1 { // every machine has a default.nix
			label = f.Path
		}
		if f.Dirty {
			label += " ●"
		}
		tabs = append(tabs, ui.Tab{ID: f.Path, Label: label})
	}
	on := v.Active
	if v.deleted != "" {
		on = goneTab
		tabs = append(tabs, ui.Tab{ID: goneTab, Label: "± " + logic.Base(v.deleted) + " (deleted)"})
	}
	d.Tabs(tabs, on, func(id string) {
		if id != goneTab {
			v.deleted, v.Active = "", id
		}
	})
	if v.deleted != "" {
		v.deletion(d)
	} else if f := v.OpenedFile(v.Active); f != nil {
		v.file(d, f)
	}
}

func (v *code) file(d *ui.Doc, f *app.File) {
	edit := func() { v.EditFile(f.Path) }
	save := func() { v.SaveFile(f, false) }
	d.Bind("e", "edit", edit)
	var unsaved any
	if f.Dirty {
		unsaved = ui.Paint(ui.Yellow, "● unsaved")
		d.Bind("ctrl+s", "save", save)
	}
	var format *ui.Ctl
	if strings.HasSuffix(f.Path, ".nix") {
		do := func() { v.FormatFile(f) }
		format = ui.Button("Format", do).Hint("Format with nixfmt (Shift+Alt+F)")
		d.Bind("alt+shift+f", "format", do)
	}
	d.Flow(ui.Muted(f.Path), unsaved)
	d.Flow(ui.ButtonAs(ui.Primary, "Edit", edit).Name("edit-file").Hint("Open it in your editor; it is saved when that closes"), format,
		ui.Button("Save", save).Off(!f.Dirty).Hint("Save (Ctrl+S)"), ui.Button("Close", func() { v.CloseFile(f) }).Name("close-file").Hint("Close "+f.Path))
	var web *ui.Ctl
	if v.Info != nil && v.Info.Web != "" && v.Status != nil && v.Status.Upstream != "" {
		web = ui.Link("Open in Forgejo ↗", func() { v.OpenURL(logic.FileURL(v.Info.Web, v.Status.Branch, f.Path)) }).Hint("The pushed version of " + f.Path + " on Forgejo")
	}
	d.Flow(ui.Link("History of this file", func() { v.Open(historyOf(f.Path)) }), web)
	if f.Conflict {
		d.Gap()
		d.Note(ui.Warn, ui.Strong(f.Path+" changed on disk"), " after you opened it (another save, a git operation or an API client).")
		d.Flow(ui.Button("Reload from disk", func() { v.ReloadFile(f) }), ui.Muted("drops your edits"))
		d.Flow(ui.ButtonAs(ui.Danger, "Overwrite", func() { v.SaveFile(f, true) }), ui.Muted("replaces the file on disk with your version"))
	}
	d.Rule()
	v.view.draw(d, "text:"+f.Path, d.Left(5), f.Text)
}

// deletion is what git deleted of a file that is not there any more.
func (v *code) deletion(d *ui.Doc) {
	path := v.deleted
	v.gone.Load(v.App, path, func() ([]app.DiffFile, error) {
		unstaged, err := v.API.Diff(false, path)
		if err != nil {
			return nil, err
		}
		staged, err := v.API.Diff(true, path)
		return bothParts(staged, unstaged), err
	})
	d.Flow(ui.Strong("Working tree changes"), ui.Muted(path))
	d.Flow(ui.Button("Refresh", v.gone.Reset).Name("refresh-deleted"), ui.Button("Close", func() { v.deleted = "" }).Name("close-file"),
		ui.Link("History of this file", func() { v.Open(historyOf(path)) }))
	d.Rule()
	switch {
	case v.gone.Err != nil:
		d.Note(ui.Err, v.gone.Err.Error())
	case v.gone.Loading:
		d.Busy("Loading…")
	default:
		d.Scroll("deleted", d.Left(5), false, func(d *ui.Doc) { v.Diff(d, "deleted", v.gone.Val) })
	}
}
