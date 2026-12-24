package deploy

import (
	"bytes"
	"embed"
	"fmt"
	"text/template"
)

//go:embed templates/*.tmpl
var tmplFS embed.FS

// tmplCtx is what the compose templates see — deliberately WITHOUT Secrets, so
// a template mistake can't embed a credential outside .env.
type tmplCtx struct {
	Answers
	Pins map[string]string
}

// envCtx is the one context that carries secrets; only env.tmpl gets it.
type envCtx struct {
	tmplCtx
	S Secrets
}

// Rendered is the complete on-disk deployment the install command writes.
type Rendered struct {
	Files       map[string][]byte
	ComposeArgs []string
}

// Generate renders the deployment. It validates cross-field requirements and
// never touches the filesystem.
//
// Access networking is the operator's own: the stack publishes the dashboard
// port and Jam voice's port on the host, and nothing here terminates TLS or
// joins a tailnet. An install with its own VPN (Answers.OwnVPN) runs inside
// that file's gluetun instead, which publishes them; the file is passed to
// compose as it is and never rendered here.
func Generate(a Answers, s Secrets, m Manifest) (Rendered, error) {
	if a.MusicDir == "" {
		return Rendered{}, fmt.Errorf("music dir is required")
	}
	if a.VoicePort == 0 {
		a.VoicePort = DefaultVoicePort
	}
	if err := VoicePortProblem(a.VoicePort, a.Port, a.OwnVPN); err != nil {
		return Rendered{}, fmt.Errorf("voice port %d: %w", a.VoicePort, err)
	}

	pins := map[string]string{}
	for k, v := range m.Images {
		pins[k] = v
	}

	ctx := tmplCtx{Answers: a, Pins: pins}
	out := Rendered{Files: map[string][]byte{}, ComposeArgs: []string{"-f", "compose.yaml"}}

	render := func(name, target string, data any) error {
		t, err := template.New(name).Funcs(template.FuncMap{"q": quoteEnv}).ParseFS(tmplFS, "templates/"+name)
		if err != nil {
			return err
		}
		var b bytes.Buffer
		if err := t.Execute(&b, data); err != nil {
			return err
		}
		out.Files[target] = b.Bytes()
		return nil
	}
	if err := render("compose.yaml.tmpl", "compose.yaml", ctx); err != nil {
		return Rendered{}, err
	}
	if a.OwnVPN {
		out.ComposeArgs = append(out.ComposeArgs, "-f", VPNOverlay)
	}
	if err := render("env.tmpl", ".env", envCtx{tmplCtx: ctx, S: s}); err != nil {
		return Rendered{}, err
	}
	return out, nil
}
