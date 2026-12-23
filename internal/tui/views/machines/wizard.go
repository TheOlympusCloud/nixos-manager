package machines

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// wizard makes a machine: its name and architecture, role, first user,
// platform with the boot loader and hardware or a disk layout, then a preview
// of the files.
type wizard struct {
	*app.App
	dlg   *app.Dialog
	step  int
	flake app.Res[string] // flake.nix: whether it picks up hosts/<name>/ by itself (the starter flake does)

	name         ui.Input
	system, role string
	packages     []string // what it starts with, when changed from the role's; nil: the role's own
	pkg          ui.Input

	// The first user, as Users → Add user makes one; none while the name is empty.
	user, keys  ui.Input
	wheel, home bool

	platform   string
	anywhere   bool // nixos-anywhere installs it on a disko layout, instead of NixOS installed by hand
	boot, disk string
	device     ui.Input
	grubDevice ui.Input // its own: a disk typed for GRUB must never pre-fill the disk nixos-anywhere erases
	hardware   ui.Input

	file     string // the one Review shows
	creating bool
}

var wizardSteps = []string{"Name", "Role", "User", "Platform", "Review"}

func newWizard(a *app.App) *wizard {
	w := &wizard{App: a, system: "x86_64-linux", role: "server", wheel: true, platform: "hardware", boot: "uefi", disk: "ext4", file: "managed.json"}
	w.keys.Multi, w.hardware.Multi = true, true
	w.dlg = &app.Dialog{Title: "New machine", Foot: "Esc close", W: 96, Draw: w.draw}
	return w
}

func (w *wizard) show() {
	w.to(0)
	w.Show(w.dlg)
}

// to goes to a step: into its first field, or to Next where everything has an answer already.
func (w *wizard) to(step int) {
	w.step = step
	w.dlg.Tag = fmt.Sprintf("%d / %d", step+1, len(wizardSteps))
	w.dlg.Focus(map[int]string{0: "step0/name", 2: "step2/user"}[step])
	if step != 0 && step != 2 {
		w.dlg.Focus("next")
	}
}

func (w *wizard) next() {
	switch {
	case !w.complete():
	case w.step < len(wizardSteps)-1:
		w.to(w.step + 1)
	case !w.creating:
		w.create()
	}
}

func (w *wizard) create() {
	w.creating = true
	m := w.CreateMachine(w.spec())
	w.creating = false
	if m == nil {
		return
	}
	text := "Add " + m.Name + " to flake.nix to finish: the snippet is on its page."
	if m.InputSnippet != "" {
		text = "Add the disko input to flake.nix, then Lock: " + m.Name + "'s disk layout needs it."
	} else if m.Registered {
		text = m.Name + " is in hosts/" + m.Name + "/; it is being evaluated now."
	}
	w.Toast(app.Toast{Kind: app.ToastOK, Title: "Created " + m.Name, Text: text, Actions: []app.Do{{Label: "Review in Changes", Run: func() { w.Open("changes") }}}})
	w.Open(app.MachineLink(m.Name))
	w.dlg.Close()
}

// ---- what was answered ----

// lxc: a container has no hardware configuration, boot loader or disks.
func (w *wizard) lxc() bool    { return w.platform == "proxmox-lxc" }
func (w *wizard) layout() bool { return !w.lxc() && w.anywhere }

// grubBIOS: installed by hand on BIOS, GRUB goes on a disk. GRUB's BIOS target is x86 only.
func (w *wizard) grubBIOS() bool {
	return !w.lxc() && !w.anywhere && w.system == "x86_64-linux" && w.boot == "bios"
}

func (w *wizard) preset() logic.Role {
	return logic.Roles[slices.IndexFunc(logic.Roles, func(r logic.Role) bool { return r.Role == w.role })]
}

func (w *wizard) chosen() []string {
	if w.packages != nil {
		return w.packages
	}
	return w.preset().Packages
}

var attribute = regexp.MustCompile(`^[A-Za-z0-9_+-][A-Za-z0-9_+'-]*(\.[A-Za-z0-9_+-][A-Za-z0-9_+'-]*)*$`)

func packageProblem(attr string) string {
	if attr == "" || attribute.MatchString(attr) {
		return ""
	}
	return "A nixpkgs attribute, such as htop."
}

func (w *wizard) addPackage() {
	p := w.pkg.Trim()
	if p == "" || packageProblem(p) != "" {
		return
	}
	if !slices.Contains(w.chosen(), p) {
		w.packages = append(slices.Clone(w.chosen()), p)
	}
	w.pkg.Set("")
}

func (w *wizard) leaveOut(attr string) {
	w.packages = slices.DeleteFunc(slices.Clone(w.chosen()), func(p string) bool { return p == attr })
}

func (w *wizard) nameProblem() string {
	var taken []string
	for _, h := range w.Hosts() {
		taken = append(taken, h.Name)
	}
	for name := range w.Created {
		taken = append(taken, name)
	}
	for _, e := range w.Entries {
		if name, ok := strings.CutPrefix(e.Path, "hosts/"); ok && e.Dir && !strings.Contains(name, "/") {
			taken = append(taken, name)
		}
	}
	return logic.MachineNameProblem(w.name.Trim(), taken)
}

func (w *wizard) userProblem() string {
	name := w.user.Trim()
	if name == "" && w.keys.Trim() != "" {
		return "Give the keys a user name, or clear them."
	}
	return logic.UserNameProblem(name, nil)
}

// userKeys are the keys pasted, or what is wrong with them.
func (w *wizard) userKeys() (keys []string, problem string) {
	if w.keys.Trim() == "" {
		return nil, ""
	}
	return logic.ParseSSHKeys(w.keys.Text())
}

func (w *wizard) spec() core.MachineSpec {
	s := core.MachineSpec{Name: w.name.Trim(), System: w.system, Role: w.role, Platform: w.platform, Packages: w.packages}
	if name := w.user.Trim(); name != "" {
		keys, _ := w.userKeys()
		s.User = &core.MachineUser{Name: name, Keys: keys, Wheel: w.wheel, Home: w.home}
	}
	switch {
	case w.lxc():
		return s
	case w.layout():
		s.Disk, s.Device = w.disk, w.device.Trim()
		return s
	case w.grubBIOS():
		s.Boot, s.Device = "bios", w.grubDevice.Trim()
	default:
		s.Boot = "uefi"
	}
	if w.hardware.Trim() != "" {
		s.Hardware = w.hardware.Text()
	}
	return s
}

// complete says whether the step on screen has what it needs.
func (w *wizard) complete() bool {
	disk := func(in ui.Input) bool { return in.Trim() != "" && logic.DeviceProblem(in.Trim()) == "" }
	switch w.step {
	case 0:
		return w.name.Trim() != "" && w.nameProblem() == ""
	case 2:
		_, keys := w.userKeys()
		return w.userProblem() == "" && keys == ""
	case 3:
		switch {
		case w.lxc():
			return true
		case w.layout():
			return disk(w.device)
		}
		bad, _ := logic.HardwareCheck(w.hardware.Text())
		return bad == "" && (!w.grubBIOS() || disk(w.grubDevice))
	}
	return true
}

// ---- the window ----

func (w *wizard) draw(d *ui.Doc) {
	w.flake.Load(w.App, "", func() (string, error) {
		f, err := w.API.File("flake.nix")
		return f.Content, err
	})
	var steps []any
	rule := "────"
	if d.W < 62 {
		rule = "─"
	}
	for i, s := range wizardSteps {
		if i > 0 {
			steps = append(steps, ui.Paint(ui.LineC, rule))
		}
		switch {
		case i < w.step:
			steps = append(steps, ui.LinkOn(ui.L(ui.Paint(ui.Green, "✓ "+s)), func() { w.to(i) }).Name("go:"+s).Hint("Back to "+s))
		case i == w.step:
			steps = append(steps, ui.L(" "+s+" ").Reverse(ui.Accent))
		default:
			steps = append(steps, ui.Faint(s))
		}
	}
	d.Flow(steps...)
	d.Gap()
	body := []func(*ui.Doc){w.nameStep, w.roleStep, w.userStep, w.platformStep, w.review}[w.step]
	d.Scroll(fmt.Sprintf("step%d", w.step), max(6, min(34, d.Rows-d.Len()-2)), false, body) // the buttons stay in place under it
	d.Gap()
	var back *ui.Ctl
	if w.step > 0 {
		back = ui.Button("‹ Back", func() { w.to(w.step - 1) }).Name("back")
	}
	label := "Next ›"
	switch {
	case w.creating:
		label = "Creating…"
	case w.step == len(wizardSteps)-1:
		label = "Create " + w.name.Trim()
	}
	d.Flow(back, ui.ButtonAs(ui.Primary, label, w.next).Name("next").Off(!w.complete() || w.creating), ui.Button("Cancel", w.dlg.Close))
}

// choice is one of a few answers, in a frame of its own.
type choice struct {
	id, label, aside, note string
	gets, packages         []string
}

// rows are what is under its label, w cells wide.
func (c choice) rows(w int) []ui.Line {
	out := ui.L(ui.Muted(c.note)).Wrap(w, "")
	if len(c.gets) > 0 {
		out = append(out, nil)
	}
	for _, g := range c.gets {
		out = append(out, ui.L(ui.Paint(ui.Green, "✓ "), g).Wrap(w, "  ")...)
	}
	if len(c.packages) > 0 {
		out = append(append(out, nil), ui.L(ui.Code(strings.Join(c.packages, "  "))).Wrap(w, "")...)
	}
	return out
}

// choices draws them side by side, all of one height.
func choices(d *ui.Doc, current string, all []choice, pick func(id string)) {
	const low = 25
	per := max(1, min(len(all), (d.W+2)/(low+2))) // as Grid puts them
	width, height := (d.W-2*(per-1))/per-4, 0
	for _, c := range all {
		height = max(height, len(c.rows(width)))
	}
	d.Grid(low, len(all), func(i int, d *ui.Doc) {
		c := all[i]
		f := ui.Frame{Lift: true, H: height + 3}
		if per == 1 {
			f.H = 0
		}
		if c.id == current {
			f.Kind, f.Tone = ui.Heavy, ui.Info
		}
		d.Frame(f, func(d *ui.Doc) {
			d.Flow(ui.Radio(c.label, c.id == current, func() { pick(c.id) }), ui.Faint(c.aside))
			d.Lines(c.rows(d.W))
		})
	})
}

// registers says whether the flake finds the machines in hosts/ by itself.
func registers(flake string) bool { return strings.Contains(flake, "readDir ./hosts") }

// shortcut: any mention counts; a flake without home-manager's module fails to evaluate the machine, which says so.
func mentionsHomeManager(flake string) bool { return strings.Contains(flake, "home-manager") }

// label names a part of a step.
func label(d *ui.Doc, text string, more ...any) {
	d.Gap()
	d.Text(append([]any{ui.Strong(text)}, more...)...)
}
