package machine

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// essentials are the settings most machines need, each with its value and where that is set.
type essentials struct {
	*page
	q    answers
	busy string // the option being written
}

func essentialPath(option string) []string { return logic.FillPath(logic.OptionSegments(option), nil) }

func (v *essentials) of(option string) *logic.EffectiveValue {
	return v.effective(&v.q, essentialPath(option))
}

// value is what an option is, logic.Undefined while that is not known.
func (v *essentials) value(option string) any {
	if e := v.of(option); e != nil && e.State == "value" {
		return e.Value
	}
	return logic.Undefined
}

func (v *essentials) Draw(d *ui.Doc) {
	h := v.host()
	names := slices.Clone(logic.EssentialOptions)
	for _, u := range h.Users { // to warn before locking everyone out
		names = append(names, logic.PathName(keysPath(u.Name)))
	}
	v.q.ask(v.page, names)
	if h.ManagedFile == nil {
		d.Note(ui.Info, h.Name+" is Code only: these are its current settings. Turn on editing to change them here.")
		d.Flow(v.turnOn("Turn on editing", h))
		d.Gap()
	}
	switch {
	case v.q.err != "":
		d.Frame(ui.Frame{Tone: ui.Err, Title: "Could not read the settings of " + h.Name}, func(d *ui.Doc) {
			d.Pre(v.q.err, ui.FgMuted)
			d.Flow(ui.Button("Try again", v.RetryValues))
		})
		d.Gap()
	case v.q.last == nil:
		d.Busy(ui.Muted("Reading " + logic.Plural(len(logic.EssentialOptions), "setting") + " from " + h.Name + "'s evaluation…"))
		d.Gap()
	}
	d.Grid(62, len(logic.Essentials), func(i int, d *ui.Doc) {
		g := logic.Essentials[i]
		d.Frame(ui.Frame{Title: g.Title, Tag: g.Note}, func(d *ui.Doc) {
			for _, item := range g.Items {
				d.In(item.Option, func() { v.item(d, h, item) })
			}
		})
		d.Gap()
	})
}

func (v *essentials) item(d *ui.Doc, h *core.Host, item logic.Essential) {
	e := v.of(item.Option)
	name, help := ui.L(ui.Strong(item.Label)), item.Help
	if item.When != "" && v.value(item.When) == false {
		name = ui.L(ui.Faint(item.Label))
		help = "Applies only when " + strings.ToLower(essentialLabel(item.When)) + " is on."
	}
	var value []any
	about := []any{ui.Faint(item.Option)}
	why := ""
	switch {
	case e == nil:
		if v.q.err == "" {
			value = []any{d.Spin()}
		}
	case e.State == "missing":
		value = []any{ui.Muted("Not available on " + h.Name)}
	case e.State == "error":
		value, why = []any{ui.Err.Mark(), ui.Paint(ui.Red, "Does not evaluate")}, e.Error
	default:
		value = v.control(h, item, e.Value)
		about = append(about, v.SourceTag(e.Source, e.Pending))
		if v.editable(h) && e.Source.Kind == "here" && !e.Pending {
			about = append(about, ui.Link("Reset", func() { v.reset(h, item) }).Off(v.busy == item.Option).
				Hint("Remove it from "+*h.ManagedFile+": the hand-written or default value applies again"))
		}
	}
	d.Row(ui.Row{Key: "value", Text: name, Items: value})
	d.Indent(2, func(d *ui.Doc) {
		if why != "" {
			d.Text(ui.Paint(ui.Red, why))
		}
		if ui.Width(help) <= d.W {
			about = append([]any{ui.L(ui.Muted(help), " ")}, about...)
		} else {
			d.Text(ui.Muted(help))
		}
		d.Flow(about...)
	})
}

// control is the value, with what changes it when the machine is Editable here.
func (v *essentials) control(h *core.Host, item logic.Essential, value any) []any {
	text := shown(item, value)
	state := ui.L(ui.Strong(text))
	if risky(item, value) {
		state = ui.L(ui.Paint(ui.Yellow, "▲ "+text))
	}
	state = state.Cut(40)
	busy := v.busy == item.Option
	switch {
	case !v.editable(h):
		return []any{state}
	case item.Kind == "switch" || item.Kind == "tristate":
		on := value == true || item.Kind == "tristate" && value != false
		return []any{state, ui.Switch("switch", on, func() { v.toggle(h, item, !on) }).Off(busy).Hint(item.Label + " on " + h.Name)}
	case item.Kind == "select":
		var mark any
		if risky(item, value) {
			mark = ui.Warn.Mark()
		}
		return []any{mark, ui.Choice("choice", text, func() {
			at := slices.Index(item.Choices, text)
			if i := v.Pick(item.Label, item.Choices, at); i >= 0 && i != at {
				v.write(h, item, item.Choices[i])
			}
		}).Off(busy)}
	}
	return []any{ui.LinkOn(append(state, ui.Paint(ui.Accent, " ✎")), func() { v.edit(h, item, value) }).Name("edit").Off(busy).Hint("Change " + strings.ToLower(item.Label))}
}

func (v *essentials) edit(h *core.Host, item logic.Essential, value any) {
	q := question{title: item.Label + " on " + h.Name, label: item.Help, ok: "Save", busy: "Saving…", problem: item.Check}
	if item.Suggest != nil {
		for _, s := range item.Suggest() {
			q.offers = append(q.offers, offer{text: s})
		}
	}
	q.save = func(text string) bool { return v.write(h, item, text) }
	if item.Kind == "retention" {
		q.unit, q.value = "days", "14"
		if n, ok := logic.RetentionDays(value); ok {
			q.value = strconv.Itoa(n)
		}
		q.problem = daysProblem
		q.save = func(text string) bool {
			days, _ := strconv.Atoi(text)
			return v.write(h, item, logic.WithRetention(v.value(item.Option), days))
		}
	} else if s, ok := value.(string); ok {
		q.value = s
	}
	v.ask(q)
}

func daysProblem(text string) string {
	if n, err := strconv.Atoi(text); err != nil || n < 1 || n > 3650 {
		return "Whole days, from 1 to 3650."
	}
	return ""
}

func (v *essentials) write(h *core.Host, item logic.Essential, value any) bool {
	v.busy = item.Option
	defer func() { v.busy = "" }()
	return v.SetOption(h.Name, essentialPath(item.Option), value, fmt.Sprintf("%s on %s: %s", item.Label, h.Name, shown(item, value)))
}

func (v *essentials) reset(h *core.Host, item logic.Essential) {
	v.busy = item.Option
	defer func() { v.busy = "" }()
	v.UnsetOption(h.Name, essentialPath(item.Option), item.Label+" on "+h.Name+" is back to its hand-written or default value")
}

// toggle asks first when turning it off can lock everyone out or open the machine up.
func (v *essentials) toggle(h *core.Host, item logic.Essential, on bool) {
	s := app.Spec{Danger: true}
	switch {
	case on:
	case item.Option == "services.openssh.enable":
		s.Title, s.OK = "Turn off SSH on "+h.Name+"?", "Turn off SSH"
		s.Message = "If you reach " + h.Name + " over the network, you cannot log in remotely once this is deployed."
	case item.Option == passwordLogins && v.q.last != nil && v.keys(h) == 0:
		s.Title, s.OK = "Nobody has an SSH key", "Turn off anyway"
		s.Message = "No user on " + h.Name + " has an authorized SSH key. With password logins off, nobody can log in over SSH. Add a key in Users first."
	case item.Option == "networking.firewall.enable":
		s.Title, s.OK = "Turn off the firewall on "+h.Name+"?", "Turn off the firewall"
		s.Message = "Every port that a program listens on becomes reachable from the network."
	}
	if s.Title == "" || v.Confirm(s) {
		v.write(h, item, on)
	}
}

// keys counts the SSH keys that let someone in.
func (v *essentials) keys(h *core.Host) int {
	n := 0
	for _, u := range h.Users {
		if e := v.effective(&v.q, keysPath(u.Name)); e != nil && e.State == "value" {
			list, _ := e.Value.([]any)
			n += len(list)
		}
	}
	return n
}

func essentialLabel(option string) string {
	for _, g := range logic.Essentials {
		for _, i := range g.Items {
			if i.Option == option {
				return i.Label
			}
		}
	}
	return option
}

// shown is a value in words.
func shown(item logic.Essential, value any) string {
	text, _ := value.(string)
	switch item.Kind {
	case "switch":
		if value == true {
			return "On"
		}
		return "Off"
	case "tristate":
		switch value {
		case false:
			return "Off"
		case true:
			return "On"
		}
		return "On (NixOS default)"
	case "retention":
		if days, ok := logic.RetentionDays(value); ok {
			return logic.Plural(days, "day")
		}
		if strings.TrimSpace(text) != "" {
			return text
		}
		return "No age limit"
	}
	if value == nil || value == logic.Undefined || value == "" {
		return "Not set"
	}
	return fmt.Sprint(value)
}

// risky are values worth a second look: password logins allowed, root login with one, the firewall off.
func risky(item logic.Essential, value any) bool {
	if item.Kind == "tristate" {
		return item.Danger != nil && value != false
	}
	return item.Danger != nil && value == item.Danger
}
