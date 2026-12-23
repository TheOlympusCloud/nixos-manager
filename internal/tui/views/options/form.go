package options

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// form is one option on one target: its documentation, the control its type
// asks for, the value that applies now and the value on every machine.
type form struct {
	*app.App
	host    string
	option  core.OptionDoc
	docs    []logic.DocBlock
	segs    []logic.Seg
	control logic.Control
	inList  bool
	blanks  []string    // its <name> placeholders
	names   []*ui.Input // what fills them

	typed string      // the concrete name, as last seen
	asked string      // the one whose values are asked for: typed, once it rests
	vals  *app.Values // of asked, as last drawn

	draft   any // follows the saved value until it is edited
	touched bool
	asJSON  bool      // a nested value as JSON text, by choice
	text    *ui.Input // the draft as text: a number, a string or JSON
	item    *ui.Input // to add to a list
	tree    tree
	secret  string // picked for a user's password hash
	busy    bool
	copying *copying
}

func newForm(a *app.App, host string, o core.OptionDoc, names []string) *form {
	f := &form{App: a, host: host, option: o, segs: logic.OptionSegments(o.Name), control: logic.ControlFor(o.Type), vals: &app.Values{}, text: &ui.Input{}, item: &ui.Input{}, tree: tree{App: a}}
	if o.Description != nil {
		f.docs = logic.Docs(*o.Description)
	}
	for _, s := range f.segs {
		switch s.Kind {
		case "list":
			f.inList = true
		case "name":
			name := ""
			if len(f.blanks) < len(names) {
				name = names[len(f.blanks)]
			}
			f.blanks, f.names = append(f.blanks, s.Text), append(f.names, ui.NewInput(name))
		}
	}
	f.text.Multi = f.json() || f.control.Kind == "tree"
	f.typed = f.name()
	f.asked = f.typed
	return f
}

// ---- what the option is about ----

func (f *form) path() []string {
	names := make([]string, len(f.names))
	for i, in := range f.names {
		names[i] = in.Text()
	}
	return logic.FillPath(f.segs, names)
}

// ready says whether every placeholder has a name.
func (f *form) ready() bool {
	return !slices.ContainsFunc(f.names, func(in *ui.Input) bool { return in.Trim() == "" })
}

// name is the option's concrete name, "" when its value cannot be asked for.
func (f *form) name() string {
	if !f.ready() || f.inList {
		return ""
	}
	return logic.PathName(f.path())
}

func (f *form) managedFile() *string {
	if h := f.Home(f.host); h != nil {
		return h.ManagedFile
	}
	if h := f.Host(f.host); h != nil {
		return h.ManagedFile
	}
	return nil
}

func (f *form) editable() bool {
	return f.managedFile() != nil && !f.option.ReadOnly && !f.inList && f.Managed[f.host] != nil
}

// current is the value in the target's managed file.
func (f *form) current() (any, bool) {
	if !f.ready() {
		return logic.Undefined, false
	}
	return f.managedOn(f.host)
}

func (f *form) managedOn(host string) (any, bool) {
	if v, ok := f.ManagedValue(host, f.path()); ok {
		return v, true
	}
	return logic.Undefined, false
}

// load asks for the option's values on every machine, or on the home. A new
// evaluation asks again; until it answers the old ones stay.
func (f *form) load() {
	if f.asked == "" || f.asked != f.name() {
		f.vals = &app.Values{}
		return
	}
	var hosts []string
	if f.Home(f.host) != nil {
		hosts = []string{f.host}
	}
	v := f.ValuesOf([]string{f.asked}, hosts...)
	if v.List == nil && v.Err == "" {
		v = &app.Values{List: f.vals.List, Job: v.Job}
	}
	f.vals = v
}

// effective is a machine's final value, nil while unknown.
func (f *form) effective(host string, file *string) *logic.EffectiveValue {
	if f.asked == "" || f.asked != f.name() {
		return nil
	}
	var managed *any
	if v, ok := f.managedOn(host); ok {
		managed = &v
	}
	return logic.Effective(f.vals.Of(f.asked, host), managed, file, f.Managed[host] != nil)
}

func (f *form) now() *logic.EffectiveValue { return f.effective(f.host, f.managedFile()) }

// settle asks for the values of a name that is being typed once it rests.
func (f *form) settle() {
	name := f.name()
	if name == f.typed {
		return
	}
	f.typed, f.asked, f.copying = name, "", nil
	if name == "" {
		return
	}
	f.Later(func() {
		f.Wait(func() { time.Sleep(450 * time.Millisecond) })
		if f.typed == name {
			f.asked = name
		}
	})
}

// ---- the draft ----

// base is what the form starts from: the value set here, else the machine's
// effective value, else the documented default.
func (f *form) base() any {
	if v, ok := f.current(); ok {
		return v
	}
	if e := f.now(); e != nil && e.State == "value" && !e.Pending && logic.Copyable(e.Value) {
		return e.Value
	}
	if v, ok := logic.ParseNix(f.option.Default); ok {
		return v
	}
	return logic.Undefined
}

func (f *form) json() bool { return f.control.Kind == "json" || f.control.Kind == "tree" && f.asJSON }

// follow makes an untouched draft the value that applies.
func (f *form) follow() {
	if f.touched {
		return
	}
	f.draft = f.base()
	text := asText(f.draft)
	if f.json() {
		text = pretty(f.draft)
	}
	if f.text.Text() != text {
		f.text.Set(text)
	}
}

func (f *form) edit(v any) { f.draft, f.touched = v, true }

func (f *form) undo() {
	f.touched, f.secret = false, ""
	f.tree.reset()
}

func asText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	}
	if v == logic.Undefined {
		return ""
	}
	return logic.JSON(v)
}

func pretty(v any) string {
	if v == logic.Undefined {
		return ""
	}
	var b bytes.Buffer
	if json.Indent(&b, []byte(logic.JSON(v)), "", "  ") != nil {
		return logic.JSON(v)
	}
	return b.String()
}

// whole is a number field's text as a value: what is no whole number stays text, for the problem to say so.
func whole(text string) any {
	if strings.TrimSpace(text) == "" {
		return logic.Undefined
	}
	if v, problem := logic.ParseValue("int", text); problem == "" {
		return v
	}
	return text
}

func parseJSON(text string) (v any, err error) {
	if err = json.Unmarshal([]byte(text), &v); err != nil { // all of it, which a Decoder does not check
		return nil, err
	}
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	v = nil
	return v, dec.Decode(&v)
}

// emptyValue is what a nested form starts from without a value.
func (f *form) emptyValue() any {
	if strings.HasPrefix(f.option.Type, "list of") {
		return []any{}
	}
	return map[string]any{}
}

func (f *form) nested() any {
	if f.draft == nil || f.draft == logic.Undefined {
		return f.emptyValue()
	}
	return f.draft
}

func (f *form) value() any {
	if f.json() {
		v, err := parseJSON(f.text.Text())
		if err != nil {
			return logic.Undefined
		}
		return v
	}
	return f.draft
}

// scalarProblem says why a single value does not fit its control, or "".
func scalarProblem(s logic.Scalar, v any) string {
	switch s.Kind {
	case "number":
		n, ok := v.(json.Number)
		x, err := n.Float64()
		switch {
		case !ok || err != nil || x != math.Trunc(x):
			return "Enter a whole number."
		case s.Min != nil && x < *s.Min:
			return "At least " + logic.JSON(*s.Min) + "."
		case s.Max != nil && x > *s.Max:
			return "At most " + logic.JSON(*s.Max) + "."
		}
	case "text":
		if t, ok := v.(string); ok && t == "" {
			return "Enter a value, or use Reset to go back to the default."
		} else if ok && s.NoSpaces && strings.ContainsAny(t, " \t\n\r") {
			return "No spaces allowed."
		}
	}
	return ""
}

func (f *form) problem() string {
	if !f.ready() {
		return "Name the " + strings.Join(f.blanks, " and ") + " first."
	}
	if f.json() {
		if f.text.Trim() == "" {
			return "Enter a JSON value."
		}
		v, err := parseJSON(f.text.Text())
		switch {
		case err != nil:
			return "Not valid JSON: " + err.Error()
		case v == nil:
			return "null cannot be stored; use Reset instead."
		}
		return ""
	}
	if f.control.Kind == "list" {
		items, _ := f.draft.([]any)
		for _, x := range items {
			if p := scalarProblem(*f.control.Item, x); p != "" {
				return logic.JSON(x) + ": " + p
			}
		}
		return ""
	}
	if f.draft == nil || f.draft == logic.Undefined {
		return "Pick a value."
	}
	if f.control.Kind == "tree" && f.tree.bad {
		return "Enter a number."
	}
	return scalarProblem(f.control.Scalar, f.draft)
}

// waiting says whether a value that is written whole has to wait for the one
// that applies now, rather than overwrite hand-written entries with an edited default.
func (f *form) waiting() bool {
	if _, set := f.current(); set || f.name() == "" || f.vals.Err != "" {
		return false
	}
	switch f.control.Kind {
	case "list", "json", "tree":
		e := f.now()
		return e == nil || e.State == "value" && e.Pending
	}
	return false
}

func (f *form) changed() bool {
	v, set := f.current()
	return f.touched && (!set || !logic.Same(f.value(), v))
}

func (f *form) savable() bool { return f.changed() && f.problem() == "" && !f.waiting() }

// ---- edits ----

func (f *form) save() {
	if f.busy || !f.savable() {
		return
	}
	f.busy = true
	defer func() { f.busy = false }()
	path, value, name := f.path(), f.value(), f.secret
	if name != "" && value == logic.SecretPath(name, true) { // sops-nix must decrypt it before users are made
		s := f.secretNamed(name)
		if (s == nil || s.Path != value) && !f.SetOption(f.host, []string{"sops", "secrets", name, "neededForUsers"}, true,
			"Set "+name+" to be decrypted before users are made on "+app.TargetName(f.host)) {
			return
		}
	}
	if f.SetOption(f.host, path, value, "") {
		f.undo()
	}
}

func (f *form) reset() {
	if f.busy {
		return
	}
	f.busy = true
	if f.UnsetOption(f.host, f.path(), "") {
		f.undo()
	}
	f.busy = false
}

// secrets are the machine's own, for an option that takes a file's path.
func (f *form) secrets() []core.HostSecret {
	h := f.Host(f.host)
	if h == nil || !f.ready() || f.inList || !logic.TakesSecretFile(f.path(), f.option.Type) {
		return nil
	}
	return h.Secrets
}

func (f *form) secretNamed(name string) *core.HostSecret {
	all := f.secrets()
	if i := slices.IndexFunc(all, func(s core.HostSecret) bool { return s.Name == name }); i >= 0 {
		return &all[i]
	}
	return nil
}

func (f *form) pickSecret() {
	all := f.secrets()
	names := make([]string, len(all))
	for i, s := range all {
		names[i] = s.Name
	}
	i := f.Pick("Use a secret", names, -1)
	if i < 0 {
		return
	}
	s := all[i]
	path := s.Path
	if f.secret = ""; logic.ForUsers(f.path()) {
		f.secret, path = s.Name, logic.SecretPath(s.Name, true)
	}
	f.edit(path)
	f.text.Set(path)
}

// toggleJSON switches a nested form to JSON text and back, carrying the value over.
func (f *form) toggleJSON() {
	if !f.asJSON {
		f.asJSON = true
		f.text.Set(pretty(f.nested()))
		return
	}
	// what is no set or list stays in JSON, where the problem shows
	switch v, _ := parseJSON(f.text.Text()); v.(type) {
	case map[string]any, []any:
		f.asJSON, f.draft = false, v
		f.tree.reset()
	}
}

func (f *form) addItem(v any) {
	items, _ := f.draft.([]any)
	f.edit(append(slices.Clip(items), v))
	f.item.Set("")
}

// ---- the page ----

func (f *form) Draw(d *ui.Doc) {
	f.settle()
	f.load()
	f.follow()
	o := f.option
	d.Frame(ui.Frame{Title: o.Name}, func(d *ui.Doc) {
		if ui.Width(o.Name)+4 > d.W { // the frame cut it
			d.Text(ui.Strong(o.Name))
		}
		d.Text(ui.Paint(ui.Accent, o.Type))
		d.Gap()
		drawDocs(d, f.docs, f.OpenURL)
		d.Gap()
		nix(d, "Default", o.Default)
		nix(d, "Example", o.Example)
		f.locked(d)
		f.ask(d)
		if f.name() != "" {
			f.drawNow(d)
		}
		if f.editable() {
			f.editor(d)
		}
		if f.name() != "" && f.Home(f.host) == nil && len(f.Healthy()) > 1 {
			f.compare(d)
		}
	})
}

// nix shows a default or an example, a short one on one line.
func nix(d *ui.Doc, label string, src *string) {
	if src == nil {
		return
	}
	text := strings.TrimSpace(*src)
	if len(text) <= 80 {
		lines := strings.Split(text, "\n")
		for i := range lines {
			lines[i] = strings.TrimSpace(lines[i])
		}
		text = strings.Join(lines, " ")
	}
	if !strings.Contains(text, "\n") {
		d.Hang(ui.Muted(label+" "), ui.Paint(ui.Yellow, text))
		return
	}
	d.Line(ui.Muted(label))
	d.Indent(2, func(d *ui.Doc) { d.Pre(text, ui.Yellow) })
}

// locked says why the option cannot be set here.
func (f *form) locked(d *ui.Doc) {
	if f.editable() {
		return
	}
	target := app.TargetName(f.host)
	d.Gap()
	switch {
	case f.option.ReadOnly:
		d.Note(ui.Info, "Read-only: NixOS computes this option; it cannot be set.")
	case f.inList:
		d.Note(ui.Info, "This option sits inside a list of submodules, which a settings path cannot address. Set it in Code.")
	case f.managedFile() == nil:
		d.Note(ui.Info, target+" is Code only: change options in its Nix files, or turn on editing to set them here.")
		d.Flow(ui.Link("Turn on editing", func() { f.Open(app.MachineLink(f.host)) }).Hint("Open " + target))
	default:
		d.Busy(ui.Muted("Reading what is set on " + target + "…"))
	}
}

// ask is a field for every <name> in the option's name.
func (f *form) ask(d *ui.Doc) {
	if f.inList || len(f.names) == 0 {
		return
	}
	d.Gap()
	for i, in := range f.names {
		d.Ask(strings.Trim(f.blanks[i], "<>"), ui.Field{In: in, Name: "name:" + fmt.Sprint(i), W: min(d.W, 40), Hint: f.blanks[i], Change: f.undo}.Ctl())
		if i == 0 {
			f.suggest(d, in)
		}
	}
}

// suggest offers the names already set under the first placeholder, such as the existing virtual hosts.
func (f *form) suggest(d *ui.Doc, in *ui.Input) {
	i := slices.IndexFunc(f.segs, func(s logic.Seg) bool { return s.Kind == "name" })
	v, _ := f.ManagedValue(f.host, logic.FillPath(f.segs[:i], nil))
	set, _ := v.(map[string]any)
	items := []any{}
	for _, name := range sortedKeys(set) {
		if name != in.Text() && strings.Contains(name, in.Trim()) && len(items) < 20 {
			items = append(items, ui.Link(name, func() { in.Set(name); f.undo() }).Name("known:"+name).Hint("Use the name "+name))
		}
	}
	if len(items) > 0 {
		d.Flow(append([]any{ui.Muted("Set here:")}, items...)...)
	}
}

// drawNow is the value that applies on the target, and why.
func (f *form) drawNow(d *ui.Doc) {
	target := app.TargetName(f.host)
	on := ui.Muted("On " + target + " ")
	vals, e := f.vals, f.now()
	d.Gap()
	switch {
	case vals.Err != "":
		d.Hang(on, ui.Err.Mark(), " ", ui.Paint(ui.Red, vals.Err))
		return
	case e == nil:
		text := "Reading its value…"
		if vals.Job != "" {
			text = "Evaluating " + target + "…"
		}
		d.Hang(on, d.Spin(), " ", ui.Muted(text))
		return
	case e.State == "missing" && len(f.names) > 0:
		names := make([]string, len(f.names))
		for i, in := range f.names {
			names[i] = "“" + in.Text() + "”"
		}
		d.Hang(on, ui.Muted("Nothing is set for "+strings.Join(names, ", ")+" on "+target+" yet."))
		return
	case e.State == "missing":
		d.Hang(on, ui.Muted(target+" has no such option: none of its modules declares it."))
		return
	case e.State == "error":
		d.Hang(on, ui.Err.Mark(), " ", ui.Paint(ui.Red, "Could not evaluate it: "+logic.FirstLine(e.Error)))
		return
	}
	f.long(d, "now", on, logic.ShowValue(e.Value))
	d.Flow(f.SourceTag(e.Source, e.Pending))
	if e.Pending || f.option.ReadOnly {
		return
	}
	switch {
	case e.Source.Kind == "here":
		d.Text(ui.Muted("Set here, so it is " + target + "'s final value: a value set here wins over hand-written Nix (only lib.mkForce beats it)."))
	case e.Source.Kind == "code" && f.editable():
		d.Text(ui.Muted("Written by hand. Saving a value here overrides it: values set here win over hand-written Nix."))
	case e.Source.Kind == "code":
		d.Text(ui.Muted("Change it in " + e.Source.File + "."))
	default:
		d.Text(ui.Muted("Nothing in the repository sets it, so NixOS's default applies."))
	}
}

const longValue = 4 // rows a value takes before the rest folds

// long shows a value whole, or the start of a very long one until asked.
func (f *form) long(d *ui.Doc, name string, mark ui.Span, value string) {
	key := "value:" + f.asked + ":" + name
	rows := append(ui.L(mark, " "), ui.Code(value)).Wrap(d.W, strings.Repeat(" ", ui.Width(mark.Text)+1))
	folded := f.Folded(key, true)
	if len(rows) <= longValue+1 {
		d.Lines(rows)
		return
	}
	label := "Show less"
	if folded {
		rows, label = rows[:longValue], "Show the whole value"
	}
	d.Lines(rows)
	d.Flow(ui.Link(label, func() { f.Fold(key, !folded) }).Name("long:" + name))
}
