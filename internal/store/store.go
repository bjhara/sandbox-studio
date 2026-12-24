// Package store keeps the app's files: settings, templates, and what the app
// remembers about each sandbox. Everything is plain text in one folder.
package store

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/goccy/go-yaml"
	"golang.org/x/crypto/ssh"

	"github.com/bjhara/sandbox-studio/internal/spec"
)

// Settings apply to every sandbox.
type Settings struct {
	// GitName and GitEmail override the identity found on this computer.
	GitName  string `json:"gitName" yaml:"gitName,omitempty"`
	GitEmail string `json:"gitEmail" yaml:"gitEmail,omitempty"`
}

// Template is a saved starting point.
type Template struct {
	ID          string    `json:"id" yaml:"-"`
	Name        string    `json:"name" yaml:"name"`
	Description string    `json:"description" yaml:"description,omitempty"`
	Spec        spec.Spec `json:"spec" yaml:"spec"`
	Prebuilt    *Prebuilt `json:"prebuilt" yaml:"prebuilt,omitempty"`
}

// Prebuilt points at a cloud snapshot with the packages already installed.
type Prebuilt struct {
	Snapshot string `json:"snapshot" yaml:"snapshot"`
	// Fingerprint identifies the choices baked in, to notice when they change.
	Fingerprint string    `json:"fingerprint" yaml:"fingerprint"`
	BuiltAt     time.Time `json:"builtAt" yaml:"builtAt"`
}

// Memory is what the app remembers about a sandbox it created.
type Memory struct {
	DetachKeys string `json:"detachKeys" yaml:"detachKeys"`
	Repo       string `json:"repo" yaml:"repo,omitempty"`
	Template   string `json:"template" yaml:"template,omitempty"`
	// OnTimeout is "stop" or "delete", so the page can warn in time.
	OnTimeout string `json:"onTimeout" yaml:"onTimeout,omitempty"`
	// IdleStop is empty for sandboxes made before it existed. They are never
	// stopped.
	IdleStop string `json:"idleStop" yaml:"idleStop,omitempty"`
	// Size tells the free sandbox of a plan from one that costs money.
	Size string `json:"size" yaml:"size,omitempty"`
	// Deadline is when the time is up. The app keeps it, because Docker starts
	// its own countdown over each time something connects to the sandbox.
	Deadline time.Time `json:"-" yaml:"deadline,omitempty"`
}

// Store reads and writes the data folder.
type Store struct {
	dir string
	mu  sync.Mutex
}

// ErrNotFound means there is no such template.
var ErrNotFound = errors.New("template not found")

// DefaultDir is the data folder in the user's configuration directory.
func DefaultDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "sandbox-studio"), nil
}

// Open prepares the data folder, adding starter templates the first time.
func Open(dir string) (*Store, error) {
	s := &Store{dir: dir}
	templates := filepath.Join(dir, "templates")
	_, err := os.Stat(templates)
	if err := os.MkdirAll(templates, 0o700); err != nil {
		return nil, err
	}
	if errors.Is(err, fs.ErrNotExist) {
		for _, t := range Starters() {
			if _, err := s.SaveTemplate(t); err != nil {
				return nil, err
			}
		}
	}
	return s, nil
}

// Dir returns the data folder.
func (s *Store) Dir() string { return s.dir }

// write replaces a file in one step, so a crash never leaves half a file.
func (s *Store) write(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".new-*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(data)
	if err := errors.Join(werr, tmp.Close()); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func (s *Store) readYAML(name string, into any) error {
	data, err := os.ReadFile(filepath.Join(s.dir, name))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := yaml.Unmarshal(data, into); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

func (s *Store) writeYAML(name string, v any) error {
	data, err := yaml.MarshalWithOptions(v, yaml.UseLiteralStyleIfMultiline(true))
	if err != nil {
		return err
	}
	return s.write(filepath.Join(s.dir, name), data)
}

// Settings returns the saved settings.
func (s *Store) Settings() (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out Settings
	return out, s.readYAML("settings.yaml", &out)
}

// SaveSettings replaces the settings.
func (s *Store) SaveSettings(v Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writeYAML("settings.yaml", v)
}

// Access is what is known about the GitHub token stored with Docker. The token
// itself is never written down here.
type Access struct {
	// Limited means a token for chosen repositories instead of the whole login.
	Limited bool      `yaml:"limited"`
	Expires time.Time `yaml:"expires,omitempty"`
}

// Expired reports whether the token no longer works.
func (a Access) Expired() bool { return !a.Expires.IsZero() && time.Now().After(a.Expires) }

// Access returns what SaveAccess saved.
func (s *Store) Access() (Access, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out Access
	return out, s.readYAML("github-access.yaml", &out)
}

// SaveAccess remembers which kind of token sandboxes use.
func (s *Store) SaveAccess(a Access) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writeYAML("github-access.yaml", a)
}

// Memories returns what is remembered, keyed by sandbox ID.
func (s *Store) Memories() (map[string]Memory, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]Memory{}
	return out, s.readYAML("sandboxes.yaml", &out)
}

// Remember saves facts about a sandbox. Nil forgets it.
func (s *Store) Remember(id string, m *Memory) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	all := map[string]Memory{}
	if err := s.readYAML("sandboxes.yaml", &all); err != nil {
		return err
	}
	if m == nil {
		delete(all, id)
	} else {
		all[id] = *m
	}
	return s.writeYAML("sandboxes.yaml", all)
}

// SetDeadline changes when the time of a known sandbox is up. Zero means that
// there is no deadline for now.
func (s *Store) SetDeadline(id string, t time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	all := map[string]Memory{}
	if err := s.readYAML("sandboxes.yaml", &all); err != nil {
		return err
	}
	m, ok := all[id]
	if !ok || m.Deadline.Equal(t) {
		return nil
	}
	m.Deadline = t.UTC()
	all[id] = m
	return s.writeYAML("sandboxes.yaml", all)
}

var idRE = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func slug(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
			b.WriteByte('-')
		}
	}
	if out := strings.Trim(b.String(), "-"); out != "" {
		return out
	}
	return "template"
}

// Templates returns all templates by name. A file that cannot be read is
// reported in the second value and does not hide the others.
func (s *Store) Templates() ([]Template, []string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	files, err := filepath.Glob(filepath.Join(s.dir, "templates", "*.yaml"))
	if err != nil {
		return nil, nil, err
	}
	out, broken := []Template{}, []string{}
	for _, f := range files {
		t, err := s.template(strings.TrimSuffix(filepath.Base(f), ".yaml"))
		if err != nil {
			broken = append(broken, err.Error())
			continue
		}
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b Template) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out, broken, nil
}

// Template returns one template.
func (s *Store) Template(id string) (Template, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.template(id)
}

func (s *Store) template(id string) (Template, error) {
	if !idRE.MatchString(id) {
		return Template{}, ErrNotFound
	}
	data, err := os.ReadFile(filepath.Join(s.dir, "templates", id+".yaml"))
	if errors.Is(err, fs.ErrNotExist) {
		return Template{}, ErrNotFound
	}
	if err != nil {
		return Template{}, err
	}
	t, err := ParseTemplate(data)
	if err != nil {
		return Template{}, fmt.Errorf("%s.yaml: %w", id, err)
	}
	t.ID = id
	return t, nil
}

// ParseTemplate reads a template file, filling gaps with the defaults.
func ParseTemplate(data []byte) (Template, error) {
	t := Template{Spec: spec.Default()}
	if err := yaml.Unmarshal(data, &t); err != nil {
		return t, err
	}
	if strings.TrimSpace(t.Name) == "" {
		return t, errors.New("the template has no name")
	}
	return t, t.Spec.ValidateTemplate()
}

// FormatTemplate writes a template as a shareable file.
func FormatTemplate(t Template) ([]byte, error) {
	t.Prebuilt = nil
	return yaml.MarshalWithOptions(t, yaml.UseLiteralStyleIfMultiline(true))
}

// SaveTemplate creates or replaces a template. An empty ID creates one with a
// file name derived from its name.
func (s *Store) SaveTemplate(t Template) (Template, error) {
	t.Name = strings.TrimSpace(t.Name)
	if t.Name == "" {
		return t, spec.Problems{"templateName": "Give the template a name"}
	}
	t.Spec.Name = ""
	if err := t.Spec.ValidateTemplate(); err != nil {
		return t, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if t.ID == "" {
		base := slug(t.Name)
		t.ID = base
		for n := 2; ; n++ {
			if _, err := os.Stat(filepath.Join(s.dir, "templates", t.ID+".yaml")); errors.Is(err, fs.ErrNotExist) {
				break
			}
			t.ID = fmt.Sprintf("%s-%d", base, n)
		}
	} else if !idRE.MatchString(t.ID) {
		return t, ErrNotFound
	}
	return t, s.writeYAML(filepath.Join("templates", t.ID+".yaml"), t)
}

// DeleteTemplate removes a template file.
func (s *Store) DeleteTemplate(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !idRE.MatchString(id) {
		return ErrNotFound
	}
	err := os.Remove(filepath.Join(s.dir, "templates", id+".yaml"))
	if errors.Is(err, fs.ErrNotExist) {
		return ErrNotFound
	}
	return err
}

// Token returns the secret that protects the web page, creating it once.
func (s *Store) Token() (string, error) {
	return s.once("token", func() (string, error) {
		b := make([]byte, 24)
		_, err := rand.Read(b)
		return hex.EncodeToString(b), err
	})
}

func (s *Store) once(name string, create func() (string, error)) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	path := filepath.Join(s.dir, name)
	data, err := os.ReadFile(path)
	if err == nil && len(data) > 0 {
		return string(data), nil
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	v, err := create()
	if err != nil {
		return "", err
	}
	return v, s.write(path, []byte(v))
}

// SigningKey returns the key pair for signing commits, creating a
// 3072-bit RSA key if there is none. An existing key is kept, whatever its
// type. The key is only ever registered on GitHub for signing, so it cannot be
// used to log in or push.
func (s *Store) SigningKey() (private, public string, err error) {
	private, err = s.once("signing_key", func() (string, error) {
		key, err := rsa.GenerateKey(rand.Reader, 3072)
		if err != nil {
			return "", err
		}
		block, err := ssh.MarshalPrivateKey(key, "sandbox-studio")
		if err != nil {
			return "", err
		}
		return string(pem.EncodeToMemory(block)), nil
	})
	if err != nil {
		return "", "", err
	}
	signer, err := ssh.ParsePrivateKey([]byte(private))
	if err != nil {
		return "", "", fmt.Errorf("signing_key: %w", err)
	}
	return private, strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))), nil
}
