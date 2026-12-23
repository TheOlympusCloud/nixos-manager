package machine

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

type network struct {
	*page
	q    answers
	port ui.Input
	busy bool
}

var portsPath = []string{"networking", "firewall", "allowedTCPPorts"}

func (v *network) Draw(d *ui.Doc) {
	h := v.host()
	d.Columns(98,
		ui.Col{Share: 1, Draw: func(d *ui.Doc) { v.firewall(d, h) }},
		ui.Col{Share: 1, Draw: func(d *ui.Doc) {
			d.Frame(ui.Frame{Title: "Allowed TCP ports"}, func(d *ui.Doc) { v.allowed(d, h) })
		}})
	d.Section("File systems")
	if len(h.FileSystems) == 0 {
		d.Text(ui.Muted("No file systems declared."))
		return
	}
	var rows []ui.Cells
	for _, f := range h.FileSystems {
		rows = append(rows, ui.Cells{Cells: []ui.Line{ui.L(ui.Strong(f.MountPoint)), ui.L(f.FSType), ui.L(ui.Muted(f.Device))}})
	}
	d.Table([]ui.Head{{Text: "Mount point"}, {Text: "Type"}, {Text: "Device", Grow: true}}, rows)
}

func (v *network) firewall(d *ui.Doc, h *core.Host) {
	d.Frame(ui.Frame{Title: "Firewall"}, func(d *ui.Doc) {
		if h.Ports.Firewall {
			d.Note(ui.OK, ui.Paint(ui.Green, "On: only the ports below accept connections."))
		} else {
			d.Note(ui.Warn, ui.Paint(ui.Yellow, "Off: every port is reachable."))
		}
		d.Gap()
		labelled(d, "TCP", 4, func(d *ui.Doc) { d.Text(words(ui.FgStrong, numbers(h.Ports.TCP))) })
		labelled(d, "UDP", 4, func(d *ui.Doc) { d.Text(words(ui.FgStrong, numbers(h.Ports.UDP))) })
		d.Gap()
		d.Text(ui.Muted("Every open port as evaluated, whoever opened it: services with "), ui.Code("openFirewall"), ui.Muted(", hand-written Nix, or the list below."))
	})
}

func (v *network) allowed(d *ui.Doc, h *core.Host) {
	name := logic.PathName(portsPath)
	v.q.ask(v.page, []string{name})
	e := v.effective(&v.q, portsPath)
	d.Text(ui.Muted(name))
	known := e != nil && e.State == "value"
	if known {
		d.Flow(v.SourceTag(e.Source, e.Pending))
	}
	d.Gap()
	switch {
	case v.q.err != "":
		d.Note(ui.Err, ui.Paint(ui.Red, v.q.err))
		d.Flow(ui.Button("Try again", v.RetryValues))
		return
	case e == nil:
		d.Busy(ui.Muted("Reading the list…"))
		return
	case e.State == "missing":
		d.Text(ui.Muted("Not available on " + h.Name))
	case e.State == "error":
		d.Note(ui.Err, ui.Paint(ui.Red, e.Error))
	}
	// The list is written whole, so only from a known, current value.
	can := known && !e.Pending && v.editable(h)
	ports := portsOf(e.Value)
	var chips []any
	for _, p := range ports {
		if text := strconv.Itoa(p); can {
			chips = append(chips, ui.LinkOn(ui.L(ui.Strong(text), ui.Muted(" ×"), " "), func() { v.close(h, p) }).Name("port:"+text).Off(v.busy).Hint("Close "+text))
		} else {
			chips = append(chips, ui.L(ui.Strong(text), " "))
		}
	}
	if len(ports) == 0 && known {
		chips = append(chips, ui.Muted("No TCP ports in this list."))
	}
	d.Flow(chips...)
	d.Gap()
	switch {
	case h.ManagedFile == nil:
		where := "its Nix files"
		if known && e.Source.Kind == "code" {
			where = e.Source.File
		}
		d.Text(ui.Muted(h.Name + " is Code only: open ports in " + where + "."))
	case known && e.Pending:
		d.Text(ui.Muted("Reset here: the list that applies now shows once " + h.Name + " is evaluated again."))
	case can:
		v.form(d, h, e, ports)
	}
}

func (v *network) form(d *ui.Doc, h *core.Host, e *logic.EffectiveValue, ports []int) {
	port, problem := portToOpen(v.port.Trim(), ports)
	open := func() {
		if port == 0 || v.busy {
			return
		}
		if v.save(h, append(slices.Clone(ports), port), fmt.Sprintf("Opened TCP port %d on %s", port, h.Name)) {
			v.port.Set("")
		}
	}
	var reset *ui.Ctl
	if e.Source.Kind == "here" {
		reset = ui.Button("Reset", func() {
			v.busy = true
			defer func() { v.busy = false }()
			v.UnsetOption(h.Name, portsPath, "The allowed TCP ports on "+h.Name+" come from its Nix files again")
		}).Off(v.busy).Hint("Remove the list from " + *h.ManagedFile)
	}
	d.Flow(ui.Paint(ui.Accent, "›"), ui.Field{In: &v.port, Name: "port", W: 20, Hint: "Port, e.g. 8080", Enter: open, Explain: "TCP port to open"}.Ctl(),
		ui.Button("Open port", open).Off(port == 0 || v.busy), reset)
	if problem != "" {
		d.Note(ui.Err, ui.Paint(ui.Red, problem))
	}
	if e.Source.Kind != "here" {
		d.Gap()
		d.Text(ui.Muted("Changing the list sets it here, whole: it keeps the ports above and wins over the hand-written list from then on."))
	}
}

func (v *network) close(h *core.Host, port int) {
	e := v.effective(&v.q, portsPath)
	if e == nil || e.State != "value" {
		return
	}
	rest := slices.DeleteFunc(portsOf(e.Value), func(p int) bool { return p == port })
	v.save(h, rest, fmt.Sprintf("Closed TCP port %d on %s", port, h.Name))
}

func (v *network) save(h *core.Host, ports []int, done string) bool {
	v.busy = true
	defer func() { v.busy = false }()
	slices.Sort(ports)
	return v.SetOption(h.Name, portsPath, slices.Compact(ports), done)
}

func portsOf(value any) []int {
	items, _ := value.([]any)
	out := []int{}
	for _, x := range items {
		if n, err := strconv.Atoi(fmt.Sprint(x)); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// portToOpen reads what was typed: a port that is not open yet, or 0 and why not.
func portToOpen(text string, open []int) (port int, problem string) {
	if text == "" {
		return 0, ""
	}
	n, err := strconv.Atoi(text)
	switch {
	case err != nil || n < 1 || n > 65535:
		return 0, "A port is a whole number from 1 to 65535."
	case slices.Contains(open, n):
		return 0, fmt.Sprintf("%d is already open.", n)
	}
	return n, ""
}
