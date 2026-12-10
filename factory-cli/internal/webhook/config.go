package webhook

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

const DefaultTimeout = 10 * time.Second

// Endpoint is one configured webhook destination for a single repository.
type Endpoint struct {
	Repo        string
	Name        string
	URL         string
	TokenHeader string
	TokenEnv    string
	Token       string
	Headers     []Header
	Timeout     time.Duration
}

// Header is a static request header. Values may contain ${ENV} references.
type Header struct {
	Name  string
	Value string
}

type fileConfig struct {
	Webhooks []fileEndpoint `toml:"webhook"`
}

type fileEndpoint struct {
	Repo        string   `toml:"repo"`
	Name        string   `toml:"name"`
	URL         string   `toml:"url"`
	TokenHeader string   `toml:"token_header"`
	TokenEnv    string   `toml:"token_env"`
	Token       string   `toml:"token"`
	Headers     []string `toml:"headers"`
	Timeout     string   `toml:"timeout"`
}

var envRef = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// DefaultConfigPath is ~/.config/factory-cli/config.toml.
// A missing default file leaves webhooks off.
func DefaultConfigPath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".config", "factory-cli", "config.toml")
}

// Load reads a webhook config file. A missing file is empty unless explicit is set.
func Load(path string, explicit bool) ([]Endpoint, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		if explicit {
			return nil, fmt.Errorf("webhook config path is empty")
		}
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) && !explicit {
			return nil, nil
		}
		return nil, fmt.Errorf("read webhook config: %w", err)
	}
	eps, err := Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return eps, nil
}

// Parse decodes webhook config bytes.
func Parse(data []byte) ([]Endpoint, error) {
	var file fileConfig
	if err := toml.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("parse webhook config: %w", err)
	}
	out := make([]Endpoint, 0, len(file.Webhooks))
	for i, raw := range file.Webhooks {
		ep, err := raw.endpoint()
		if err != nil {
			return nil, fmt.Errorf("webhook %d: %w", i+1, err)
		}
		out = append(out, ep)
	}
	return DedupeNames(out), nil
}

// MatchRepo returns the webhooks configured for repo (owner/name).
func MatchRepo(endpoints []Endpoint, repo string) []Endpoint {
	want := normalizeRepo(repo)
	if want == "" {
		return nil
	}
	var out []Endpoint
	for _, ep := range endpoints {
		if normalizeRepo(ep.Repo) == want {
			out = append(out, ep)
		}
	}
	return out
}

// DedupeNames assigns a unique display name within each repository.
func DedupeNames(in []Endpoint) []Endpoint {
	used := make(map[string]bool, len(in))
	out := make([]Endpoint, len(in))
	for i, ep := range in {
		base := strings.TrimSpace(ep.Name)
		if base == "" {
			base = "webhook"
		}
		name := base
		key := normalizeRepo(ep.Repo) + "\x00" + name
		if used[key] {
			for n := 2; ; n++ {
				candidate := fmt.Sprintf("%s#%d", base, n)
				key = normalizeRepo(ep.Repo) + "\x00" + candidate
				if !used[key] {
					name = candidate
					break
				}
			}
		}
		used[key] = true
		ep.Name = name
		out[i] = ep
	}
	return out
}

func normalizeRepo(repo string) string {
	return strings.ToLower(strings.Trim(strings.TrimSpace(repo), "/"))
}

func validateRepo(repo string) error {
	owner, name, ok := strings.Cut(normalizeRepo(repo), "/")
	if !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return fmt.Errorf("repo must be owner/name, got %q", repo)
	}
	return nil
}

func (raw fileEndpoint) endpoint() (Endpoint, error) {
	ep := Endpoint{
		Repo:        strings.TrimSpace(raw.Repo),
		Name:        strings.TrimSpace(raw.Name),
		URL:         strings.TrimSpace(raw.URL),
		TokenHeader: strings.TrimSpace(raw.TokenHeader),
		TokenEnv:    strings.TrimSpace(raw.TokenEnv),
		Token:       strings.TrimSpace(raw.Token),
		Timeout:     DefaultTimeout,
	}
	if raw.Timeout != "" {
		d, err := time.ParseDuration(strings.TrimSpace(raw.Timeout))
		if err != nil {
			return Endpoint{}, fmt.Errorf("invalid timeout %q: %w", raw.Timeout, err)
		}
		if d <= 0 {
			return Endpoint{}, fmt.Errorf("timeout must be positive, got %s", d)
		}
		ep.Timeout = d
	}
	for _, h := range raw.Headers {
		parsed, err := parseHeader(h)
		if err != nil {
			return Endpoint{}, err
		}
		ep.Headers = append(ep.Headers, parsed)
	}
	if err := validateRepo(ep.Repo); err != nil {
		return Endpoint{}, err
	}
	if err := ep.normalize(); err != nil {
		return Endpoint{}, err
	}
	return ep, nil
}

func (ep *Endpoint) normalize() error {
	if ep.Timeout <= 0 {
		ep.Timeout = DefaultTimeout
	}
	u, err := url.Parse(ep.URL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("webhook url must be http or https, got %q", ep.URL)
	}
	if strings.TrimSpace(ep.Name) == "" {
		ep.Name = u.Host
	}
	if !validHeaderText(ep.Token) || !validHeaderText(ep.TokenHeader) || !validHeaderText(ep.TokenEnv) {
		return fmt.Errorf("webhook %s: token or header contains a newline", ep.Name)
	}
	return nil
}

func parseHeader(s string) (Header, error) {
	name, value, ok := strings.Cut(s, ":")
	name = strings.TrimSpace(name)
	value = strings.TrimSpace(value)
	if !ok || name == "" {
		return Header{}, fmt.Errorf("invalid header %q", s)
	}
	if !validHeaderText(name) || !validHeaderText(value) {
		return Header{}, fmt.Errorf("header %s contains a newline", name)
	}
	return Header{Name: name, Value: value}, nil
}

func validHeaderText(s string) bool {
	return !strings.ContainsAny(s, "\r\n\x00")
}

func expandEnv(s string, getenv func(string) string) (string, error) {
	var missing string
	out := envRef.ReplaceAllStringFunc(s, func(match string) string {
		name := envRef.FindStringSubmatch(match)[1]
		val := getenv(name)
		if val == "" {
			missing = name
			return ""
		}
		return val
	})
	if missing != "" {
		return "", fmt.Errorf("environment variable %s is unset", missing)
	}
	return out, nil
}
