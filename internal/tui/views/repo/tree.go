package repo

import (
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// badges name git's letters in the tree.
var badges = map[string]struct {
	word string
	tone ui.Color
}{"M": {"Modified", ui.Yellow}, "A": {"Added", ui.Green}, "D": {"Deleted", ui.Red}, "R": {"Renamed", ui.Accent}, "?": {"Untracked", ui.Green}}

func (v *code) tree(d *ui.Doc, wide bool) {
	d.Flow(ui.Button("New file", func() { v.NewFile(v.folder) }), ui.Button("New folder", func() { v.NewFolder(v.folder) }),
		ui.Button("Refresh", v.Refresh), ui.Button("Collapse all", func() { clear(v.open) }))
	d.Rule()
	var files []core.FileStatus
	if v.Status != nil {
		files = v.Status.Files
	}
	nodes := logic.BuildTree(v.Entries, files)
	list := func(d *ui.Doc) {
		if len(nodes) == 0 {
			d.Text(ui.Muted("The repository is empty."))
			d.Flow(ui.Link("Create a file", func() { v.NewFile("") }))
		}
		v.nodes(d, nodes, 0)
	}
	h := d.Left(3)
	if !wide {
		h = max(6, d.Rows/3)
	}
	d.Scroll("tree", h, false, list)
}

func (v *code) nodes(d *ui.Doc, nodes []*logic.TreeNode, depth int) {
	for _, n := range nodes {
		v.node(d, n, depth)
		if n.Dir && v.open[n.Path] {
			v.nodes(d, n.Children, depth+1)
		}
	}
}

func (v *code) node(d *ui.Doc, n *logic.TreeNode, depth int) {
	name, mark := ui.L(n.Name), ui.Span{Text: "  "}
	switch {
	case n.Deleted:
		name[0].Style = ui.Style{FG: ui.FgMuted, Strike: true}
	case n.Path == v.Active && v.deleted == "":
		name[0] = ui.Span{Text: n.Name, Style: ui.Style{FG: ui.Accent, Bold: true}}
	case n.Dir && n.Changed:
		name[0].FG = ui.Yellow
	}
	hint, badge := n.Path, ui.L()
	if b, ok := badges[n.Badge]; ok {
		badge = ui.L(ui.Paint(b.tone, n.Badge))
		hint += " · " + b.word
	}
	unfold := func() { v.open[n.Path] = true }
	fold := func() { delete(v.open, n.Path) }
	row := ui.Row{Key: n.Path, Selected: v.selected == n.Path || n.Path == v.Active && v.deleted == ""}
	if !n.Deleted {
		row.Keys = map[string]func(){"f2": func() { v.MovePath(n.Path) }, "delete": func() { v.DeletePath(n.Path, n.Dir) }}
		hint += " · F2 rename, Delete removes"
	}
	if n.Dir {
		mark.Text, mark.FG = "▸ ", ui.FgMuted
		if v.open[n.Path] {
			mark.Text = "▾ "
			row.Keys["left"] = fold
		} else {
			row.Keys["right"] = unfold
		}
	}
	row.Hint = hint
	row.Text = ui.L(strings.Repeat("  ", depth), mark, name)
	row.Items = []any{badge}
	if v.selected == n.Path && !n.Deleted {
		var add *ui.Ctl
		if n.Dir {
			add = ui.Link("▤+", func() { v.NewFile(n.Path) }).Name(":new").Hint("New file in " + n.Name)
		}
		row.Items = append(row.Items, add, ui.Link("✎", func() { v.MovePath(n.Path) }).Name(":move").Hint("Rename or move "+n.Name+" (F2)"),
			ui.Link("⌫", func() { v.DeletePath(n.Path, n.Dir) }).Name(":delete").Hint("Delete "+n.Name+" (Delete)"))
	}
	row.Do = func() {
		v.selected, v.folder = n.Path, logic.Dir(n.Path)
		switch {
		case n.Dir:
			if v.folder = n.Path; v.open[n.Path] {
				fold()
			} else {
				unfold()
			}
		case n.Deleted:
			v.deleted = n.Path
			v.gone.Reset()
		default:
			v.deleted = ""
			v.OpenFile(n.Path)
		}
	}
	d.Row(row)
}
