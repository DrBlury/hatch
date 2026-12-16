// The native runtime and the browser generator share the environment grammar.
// These rules do not initialize any transport or read local files.
package serviceconfig

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var Transports = []string{"channel", "io", "sqlite", "postgres", "nats", "nats-jetstream", "rabbitmq", "kafka", "http", "aws"}

// ValidOrigins accepts exact browser origins only. A path, userinfo, wildcard,
// query, fragment or interpolation would not identify one trusted origin.
func ValidOrigins(raw string) bool {
	if raw == "" {
		return true
	}
	origins := strings.Split(raw, " ")
	if len(origins) > 32 {
		return false
	}
	for _, origin := range origins {
		u, err := url.Parse(origin)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Hostname() == "" || u.Scheme+"://"+u.Host != origin || strings.HasSuffix(u.Host, ":") {
			return false
		}
		if ip := net.ParseIP(u.Hostname()); ip == nil && !originHost.MatchString(u.Hostname()) {
			return false
		}
		if port := u.Port(); port != "" {
			n, err := strconv.Atoi(port)
			if err != nil || n < 1 || n > 65535 {
				return false
			}
		}
	}
	return true
}

var originHost = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]*$`)

type Defaults struct {
	Distributed                                             bool
	Operations                                              string
	Auth                                                    bool
	Secrets                                                 []string
	CommandTopic                                            string
	MinHTTPMessageBytes                                     int
	DB, KV                                                  string
	Mail, S3                                                bool
	Name, Transport                                         string
	API, Metrics, Dashboard, Database, Telemetry, Simulator bool
}

var envKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z_0-9]*$`)

// ParseEnv uses the same grammar when validating pending edits and loading a file.
func ParseEnv(path string, r io.Reader) (map[string]string, error) {
	values := map[string]string{}
	scan := bufio.NewScanner(r)
	for line := 1; scan.Scan(); line++ {
		s := strings.TrimSpace(strings.TrimPrefix(scan.Text(), "\ufeff"))
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		key, value, ok := strings.Cut(strings.TrimPrefix(s, "export "), "=")
		key = strings.TrimSpace(key)
		if !ok || !envKey.MatchString(key) {
			return nil, fmt.Errorf("%s:%d: expected KEY=value", path, line)
		}
		if _, ok := values[key]; ok {
			return nil, fmt.Errorf("%s:%d: duplicate %s", path, line, key)
		}
		value, _, ok = EnvValue(value)
		if !ok {
			return nil, fmt.Errorf("%s:%d: invalid quoted %s", path, line, key)
		}
		values[key] = value
	}
	return values, scan.Err()
}

// EnvValue splits an assignment after the equals sign. Use the same grammar
// when updating a key so a '#' inside an old secret is never kept as a comment.
func EnvValue(raw string) (value, suffix string, ok bool) {
	s := strings.TrimLeft(raw, " \t")
	if len(s) > 0 && (s[0] == '"' || s[0] == '\'') {
		for i := 1; i < len(s); i++ {
			if s[i] == '\\' {
				i++
				continue
			}
			if s[i] != s[0] {
				continue
			}
			rest := s[i+1:]
			trimmed := strings.TrimSpace(rest)
			return s[1:i], rest, trimmed == "" || strings.HasPrefix(trimmed, "#")
		}
		return "", "", false
	}
	for i := 1; i < len(raw); i++ {
		if raw[i] == '#' && (raw[i-1] == ' ' || raw[i-1] == '\t') {
			left := strings.TrimRight(raw[:i], " \t")
			return strings.TrimSpace(left), raw[len(left):], true
		}
	}
	left := strings.TrimRight(raw, " \t\r")
	return strings.TrimSpace(left), raw[len(left):], true
}
