package machines

import (
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// keyStep reads a booted installer's SSH host key, on a click (the handshake
// only, never a login), and approves it for the machine's secrets with its
// report token: the install copies the key to the machine, which then opens
// them. The address and the key are kept while the console runs: committing the
// secrets in Changes leaves the page that shows them.
type keyStep struct {
	*app.App
	host    string
	address ui.Input
	key     *core.HostKey
	busy    string // fetch or approve
	err     string
}

func keyStepOf(a *app.App, host string) *keyStep {
	all := memoryOf(a).keys
	if all[host] == nil {
		all[host] = &keyStep{App: a, host: host}
	}
	return all[host]
}

// ready is the address, once it can be used.
func (k *keyStep) ready() (address string, ok bool) {
	address = k.address.Trim()
	return address, address != "" && logic.AddressProblem(address) == ""
}

func (k *keyStep) fetch() {
	address, ok := k.ready()
	if !ok || k.busy != "" {
		return
	}
	k.busy, k.err, k.key = "fetch", "", nil
	key, err := k.API.FetchHostKey(address)
	k.busy = ""
	switch {
	case k.address.Trim() != address: // it is the key of another machine by now
	case err != nil:
		k.err = err.Error()
	default:
		k.key = &key
	}
}

func approved(st *core.SecretsStatus, host string) *core.SecretMachine {
	for i := range st.Machines {
		if st.Machines[i].Name == host {
			return &st.Machines[i]
		}
	}
	return nil
}

func (k *keyStep) approve(was *core.SecretMachine, set func(core.SecretsStatus)) {
	key, more := k.key, ""
	if key == nil {
		return
	}
	if was != nil {
		more = " It replaces the key approved for " + k.host + " now."
	}
	if !k.Confirm(app.Spec{
		Title: "Approve " + k.host + "'s key", OK: "Approve",
		Message: key.Fingerprint + ": is this the key of the system you booted on " + k.host + "? Compare it with ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub there. The install copies it to " + k.host + ", which decrypts its secrets with it, and whoever holds it can read them." + more,
	}) {
		return
	}
	k.busy, k.err = "approve", ""
	defer func() { k.busy = "" }()
	if _, err := k.API.SetMachineKey(k.host, key.Key); err != nil {
		k.err = err.Error()
		return
	}
	// Its report token too, so that it reports to Deployments from its first start.
	token := ", with its report token,"
	if _, err := k.API.StoreReportTokens([]string{k.host}); err != nil {
		token = ""
		k.err = "The key is approved, but " + k.host + "'s report token was not stored: " + err.Error()
	}
	k.Toast(app.Toast{Kind: app.ToastOK, Text: k.host + "'s secrets" + token + " are encrypted for this key. Commit and push them before you install.", Actions: k.ViewChanges()})
	k.All(k.Refresh, func() {
		if st, err := k.API.Secrets(); err != nil {
			k.err = err.Error()
		} else {
			set(st)
		}
	})
}

// draw is the step; set gets the secrets once they changed.
func (k *keyStep) draw(d *ui.Doc, secrets *core.SecretsStatus, set func(core.SecretsStatus)) {
	_, ready := k.ready()
	label := "Fetch host key"
	if k.busy == "fetch" {
		label = "Fetching…"
	}
	d.Flow(
		ui.Field{In: &k.address, Name: "address", W: min(40, d.W), Hint: "192.168.1.50", Enter: k.fetch, Change: func() { k.key, k.err = nil, "" }, Explain: "Address of " + k.host}.Ctl(),
		ui.Button(label, k.fetch).Name("fetch").Off(!ready || k.busy != ""),
	)
	if p := logic.AddressProblem(k.address.Trim()); p != "" {
		problem(d, p)
	}
	if k.key != nil {
		d.Text(ui.Strong(k.key.Fingerprint))
		d.Text(ui.Muted("Compare it with "), ui.Code("ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub"), ui.Muted(" on the machine."))
		if secrets != nil {
			k.secrets(d, *secrets, set)
		}
	}
	if k.err != "" {
		problem(d, k.err)
	}
}

// secrets is what the key means for the machine's secrets.
func (k *keyStep) secrets(d *ui.Doc, st core.SecretsStatus, set func(core.SecretsStatus)) {
	if len(st.Missing) > 0 {
		d.Text(ui.Muted("Secrets are off on this server (" + strings.Join(st.Missing, ", ") + " not found)."))
		return
	}
	now := approved(&st, k.host)
	if now != nil && now.Key == k.key.Key {
		d.Text(ui.Paint(ui.Green, "✓ "+k.host+"'s secrets are encrypted for this key."))
		return
	}
	if now != nil {
		warn(d, "Not the key approved for "+k.host+": its secrets do not open with this one.")
	}
	label := "Use it for secrets"
	if k.busy == "approve" {
		label = "Approving…"
	}
	d.Flow(ui.ButtonAs(ui.Primary, label, func() { k.approve(now, set) }).Name("approve").Off(k.busy != ""))
}
