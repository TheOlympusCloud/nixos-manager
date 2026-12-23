package modules

import (
	"slices"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// secrets are those in secrets/modules/<name>.json, for the machines that turn the module on.
type secrets struct {
	status      app.Res[core.SecretsStatus]
	name, value *ui.Input
}

func (v *page) drawSecrets(d *ui.Doc) {
	s := &v.secrets
	// again after each evaluation: a machine turning the module on or off changes who should open them
	s.status.Load(v.App, v.Model.Tree, v.API.Secrets)
	if !s.status.Ready || s.status.Err != nil || len(s.status.Val.Missing) > 0 { // the server keeps none
		return
	}
	d.Section("Secrets")
	d.Text(ui.Muted("Passwords and tokens only the machines with "+v.name+" on get, as "), ui.Code("/run/secrets/<name>"), ui.Muted(": kept in "), ui.Code("secrets/modules/"+v.name+".json"),
		ui.Muted(", encrypted for this server and those machines. A machine's own secret of the same name wins over it, and it wins over one for every machine."))
	d.Flow(ui.Muted("Values show only in"), ui.Link("Settings → Secrets", func() { v.Open("settings/secrets") }))
	d.Gap()
	if i := slices.IndexFunc(s.status.Val.Files, func(f core.SecretFile) bool { return f.Module == v.name }); i >= 0 && len(s.status.Val.Files[i].Names) > 0 {
		v.secretFile(d, s.status.Val.Files[i])
		d.Gap()
	}
	name := s.name.Trim()
	problem := logic.SecretNameProblem(name)
	half := min(40, (d.W-20)/2)
	d.In("secret", func() {
		d.Flow(
			ui.Field{In: s.name, Name: "name", W: half, Hint: "bsc-password", Enter: v.saveSecret, Explain: "Secret name"}.Ctl(), "=",
			ui.Field{In: s.value, Name: "value", W: half, Hint: "Encrypted before it is written", Enter: v.saveSecret, Explain: "Its value"}.Ctl(),
			ui.ButtonAs(ui.Primary, "Save secret", v.saveSecret).Off(name == "" || problem != "" || s.value.Text() == ""))
	})
	if problem != "" {
		d.Note(ui.Err, ui.Paint(ui.Red, problem))
	}
}

func (v *page) secretFile(d *ui.Doc, f core.SecretFile) {
	if len(f.Machines) > 0 {
		d.Text("Opened by " + strings.Join(f.Machines, ", "))
	} else {
		d.Text("No machine opens them yet")
	}
	note := logic.ModuleSecretsNote(f)
	if note == "" && f.Stale {
		note = "Not encrypted for exactly the machines that get them"
	}
	if note != "" {
		d.Note(ui.Warn, ui.Paint(ui.Yellow, note+"."))
	}
	if f.Stale {
		label := "Re-encrypt"
		if v.busy == "reencrypt" {
			label = "Re-encrypting…"
		}
		d.Flow(ui.Button(label, func() {
			v.changeSecrets("reencrypt", v.API.ReencryptSecrets, "Encrypted the secrets again for the machines that get them")
		}).Name("reencrypt"))
	}
	for _, n := range f.Names {
		d.Row(ui.Row{Key: "secret:" + n, Text: ui.L(ui.Code(n)), Items: []any{
			ui.Button("Change", func() { v.secrets.name.Set(n); v.secrets.value.Set("") }).Name("change").Hint("Give " + n + " another value below"),
			ui.Button("Delete", func() { v.deleteSecret(n) }).Name("delete").Off(f.Locked).Hint("Delete " + n),
		}})
	}
	if f.Locked {
		d.Text(ui.Muted("This server's key cannot open the file, so nothing can be deleted from it."))
	}
}

func (v *page) changeSecrets(key string, fn func() error, done string) {
	v.run(key, func() {
		if err := fn(); err != nil {
			v.Report(err, "")
		} else {
			v.Toast(app.Toast{Kind: app.ToastOK, Text: done, Actions: v.ViewChanges()})
		}
		v.secrets.status.Again()
		v.Refresh()
	})
}

func (v *page) saveSecret() {
	s := &v.secrets
	name, value := s.name.Trim(), s.value.Text()
	if name == "" || value == "" || logic.SecretNameProblem(name) != "" {
		return
	}
	v.changeSecrets("secret", func() error {
		err := v.API.SetSecret(v.target, name, value)
		if err == nil {
			s.name.Set("")
			s.value.Set("")
		}
		return err
	}, "Saved "+name+", encrypted for the machines with "+v.name+" on")
}

func (v *page) deleteSecret(name string) {
	if v.Confirm(app.Spec{Title: "Delete " + name, Message: "Machines with " + v.name + " on lose /run/secrets/" + name + " with the next deployment.", OK: "Delete", Danger: true}) {
		v.changeSecrets("secret:"+name, func() error { return v.API.DeleteSecret(v.target, name) }, "Deleted "+name)
	}
}
