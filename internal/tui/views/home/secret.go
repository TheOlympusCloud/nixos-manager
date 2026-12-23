package home

import (
	"slices"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

func secretNames(h core.Host) []string {
	var out []string
	for _, s := range h.Secrets {
		out = append(out, s.Name)
	}
	return out
}

// lacks says whether a machine with sops-nix does not get a secret.
func lacks(h core.Host, secret string) bool {
	return h.Secrets != nil && !slices.Contains(secretNames(h), secret)
}

// missing says what the machine's check waits for, of the secrets its home uses.
func (v *tab) missing(d *ui.Doc, t theirs, used []string) {
	used = slices.DeleteFunc(slices.Compact(slices.Sorted(slices.Values(used))), func(s string) bool { return !lacks(t.Host, s) })
	if len(used) > 0 {
		d.Note(ui.Warn, "The check of "+t.Name+" fails until it gets "+strings.Join(used, ", ")+", in Settings → Secrets.")
	}
}

// secret is a choice of one of the machine's secrets, by name, or of a new one.
func (v *tab) secret(h core.Host, name, value, label string, pick func(secret string)) *ui.Ctl {
	names := secretNames(h)
	current, shown := slices.Index(names, value), value
	switch {
	case value == "":
		shown = "Pick a secret…"
	case current < 0:
		shown = value + " (not on " + h.Name + " yet)"
	}
	return ui.Choice(name, shown, func() {
		i := v.Pick(label, append(slices.Clone(names), "New secret…"), current)
		switch {
		case i == len(names):
			if s := v.newSecret(h.Name); s != "" {
				pick(s)
			}
		case i >= 0 && names[i] != value:
			pick(names[i])
		}
	}).Hint(label)
}

// newSecret asks for a secret, whose value goes, encrypted, into the machine's
// secrets (Settings → Secrets). It returns the name, "" when there is none.
func (v *tab) newSecret(host string) (saved string) {
	name, value := &ui.Input{}, &ui.Input{Secret: true}
	dlg := &app.Dialog{Title: "New secret for " + host}
	busy := false
	save := func() {
		n := name.Trim()
		if busy || n == "" || logic.SecretNameProblem(n) != "" || value.Text() == "" {
			return
		}
		busy = true
		err := v.API.SetSecret(host, n, value.Text())
		busy = false
		if err != nil {
			v.Report(err, "Could not save "+n)
			return
		}
		value.Set("")
		saved = n
		v.Toast(app.Toast{Kind: app.ToastOK, Text: "Saved " + n + ", encrypted, for " + host})
		dlg.Close()
	}
	dlg.Draw = func(d *ui.Doc) {
		why := logic.SecretNameProblem(name.Trim())
		d.Ask("Name of the new secret", ui.Field{In: name, Name: "name", W: d.W, Hint: "music-password", Enter: save}.Ctl().Auto())
		problem(d, why)
		d.Gap()
		d.Ask("Its value", ui.Field{In: value, Name: "value", W: d.W, Enter: save}.Ctl())
		d.Gap()
		label := "Save for " + host
		if busy {
			label = "Saving…"
		}
		d.Flow(ui.ButtonAs(ui.Primary, label, save).Name("save").Off(busy || name.Trim() == "" || why != "" || value.Text() == ""), ui.Button("Cancel", dlg.Close))
	}
	v.Show(dlg)
	if saved != "" {
		v.Refresh()
	}
	return saved
}
