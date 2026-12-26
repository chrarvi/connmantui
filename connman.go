package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/creack/pty"
)

type Service struct {
	ID          string
	Name        string
	Type        string
	Favorite    bool
	AutoConnect bool
	Online      bool
}

type Technology struct {
	Name      string
	Type      string
	Powered   bool
	Connected bool
}

type Snapshot struct {
	State        string
	OfflineMode  bool
	Services     []Service
	Technologies []Technology
}

// runConnman runs connmanctl and turns "Error ..." output into a Go error,
// because connmanctl often exits 0 even when a command failed.
func runConnman(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "connmanctl", args...)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb

	err := cmd.Run()
	stdout := strings.TrimSpace(out.String())
	stderr := strings.TrimSpace(errb.String())
	combined := strings.TrimSpace(stdout + "\n" + stderr)

	if ctx.Err() == context.DeadlineExceeded {
		return "", fmt.Errorf("connmanctl %s timed out", strings.Join(args, " "))
	}
	if err != nil {
		if combined != "" {
			return "", errors.New(combined)
		}
		return "", err
	}
	if strings.HasPrefix(stdout, "Error") {
		return "", errors.New(stdout)
	}
	return stdout, nil
}

func loadSnapshot() (Snapshot, error) {
	var snap Snapshot

	stateOut, err := runConnman("state")
	if err != nil {
		return snap, err
	}
	snap.State, snap.OfflineMode = parseState(stateOut)

	techOut, err := runConnman("technologies")
	if err != nil {
		return snap, err
	}
	snap.Technologies = parseTechnologies(techOut)

	svcOut, err := runConnman("services")
	if err != nil {
		return snap, err
	}
	snap.Services = parseServices(svcOut)

	return snap, nil
}

func parseState(out string) (state string, offline bool) {
	for _, line := range strings.Split(out, "\n") {
		key, val, ok := splitProp(line)
		if !ok {
			continue
		}
		switch key {
		case "State":
			state = val
		case "OfflineMode":
			offline = val == "True"
		}
	}
	return state, offline
}

func parseServices(out string) []Service {
	var services []Service
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}

		var favorite, auto, online bool
		rest := line
		if len(line) >= 4 {
			flags := line[:4]
			favorite = flags[0] == '*'
			auto = flags[1] == 'A'
			online = flags[2] == 'O'
			rest = line[4:]
		}

		rest = strings.TrimSpace(rest)
		if rest == "" {
			continue
		}

		// The service ID is the last whitespace-separated token; names may
		// contain spaces or be missing entirely (hidden networks).
		idx := strings.LastIndexAny(rest, " \t")
		var name, id string
		if idx == -1 {
			id = rest
		} else {
			id = strings.TrimSpace(rest[idx+1:])
			name = strings.TrimSpace(rest[:idx])
		}
		if id == "" {
			continue
		}

		typ := id
		if i := strings.IndexByte(typ, '_'); i >= 0 {
			typ = typ[:i]
		}

		services = append(services, Service{
			ID:          id,
			Name:        name,
			Type:        typ,
			Favorite:    favorite,
			AutoConnect: auto,
			Online:      online,
		})
	}
	return services
}

func parseTechnologies(out string) []Technology {
	var techs []Technology
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "/net/connman/technology/") {
			typ := strings.TrimPrefix(trimmed, "/net/connman/technology/")
			techs = append(techs, Technology{Type: typ})
			continue
		}
		if len(techs) == 0 {
			continue
		}
		key, val, ok := splitProp(line)
		if !ok {
			continue
		}
		t := &techs[len(techs)-1]
		switch key {
		case "Name":
			t.Name = val
		case "Type":
			t.Type = val
		case "Powered":
			t.Powered = val == "True"
		case "Connected":
			t.Connected = val == "True"
		}
	}
	return techs
}

func splitProp(line string) (key, val string, ok bool) {
	line = strings.TrimSpace(line)
	i := strings.Index(line, "=")
	if i < 0 {
		return "", "", false
	}
	return strings.TrimSpace(line[:i]), strings.TrimSpace(line[i+1:]), true
}

func (s Service) DisplayName() string {
	if s.Name == "" {
		return "(hidden)"
	}
	return s.Name
}

func (s Service) NeedsPassphrase() bool {
	return strings.HasSuffix(s.ID, "_psk") || strings.HasSuffix(s.ID, "_wep")
}

func connectService(id string) error {
	_, err := runConnman("connect", id)
	return err
}

func disconnectService(id string) error {
	_, err := runConnman("disconnect", id)
	return err
}

func scanWifi() error {
	_, err := runConnman("scan", "wifi")
	return err
}

func setTechnology(typ string, enable bool) error {
	cmd := "disable"
	if enable {
		cmd = "enable"
	}
	_, err := runConnman(cmd, typ)
	return err
}

func setOffline(offline bool) error {
	cmd := "disable"
	if offline {
		cmd = "enable"
	}
	_, err := runConnman(cmd, "offline")
	return err
}

var ansiRE = regexp.MustCompile(`\x1b\[[0-9;?]*[a-zA-Z]`)

func stripANSI(s string) string {
	return ansiRE.ReplaceAllString(s, "")
}

// connectWithPassphrase drives connmanctl's interactive shell in a pty, since
// connecting to a protected network for the first time needs its agent.
func connectWithPassphrase(id, passphrase string) error {
	cmd := exec.Command("connmanctl")
	ptmx, err := pty.Start(cmd)
	if err != nil {
		return err
	}
	defer func() {
		_ = ptmx.Close()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	}()

	outCh := make(chan string, 64)
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := ptmx.Read(buf)
			if n > 0 {
				outCh <- string(buf[:n])
			}
			if err != nil {
				close(outCh)
				return
			}
		}
	}()

	// waitFor reads until one of needles appears. It returns the stripped
	// output accumulated during this call and the matched needle.
	waitFor := func(needles []string, timeout time.Duration) (string, string, error) {
		deadline := time.NewTimer(timeout)
		defer deadline.Stop()
		var b strings.Builder
		for {
			clean := stripANSI(b.String())
			for _, n := range needles {
				if strings.Contains(clean, n) {
					return clean, n, nil
				}
			}
			select {
			case chunk, ok := <-outCh:
				if !ok {
					clean := stripANSI(b.String())
					if clean == "" {
						return "", "", errors.New("connmanctl exited unexpectedly")
					}
					return clean, "", errors.New("connmanctl exited unexpectedly")
				}
				b.WriteString(chunk)
			case <-deadline.C:
				clean := stripANSI(b.String())
				return clean, "", fmt.Errorf("timed out waiting for connmanctl prompt (got %q)", tailString(clean, 120))
			}
		}
	}

	if _, _, err := waitFor([]string{"connmanctl> "}, 5*time.Second); err != nil {
		return err
	}

	if _, err := ptmx.Write([]byte("agent on\n")); err != nil {
		return err
	}
	clean, matched, err := waitFor([]string{"Agent registered", "Error"}, 5*time.Second)
	if err != nil {
		return err
	}
	if matched != "Agent registered" {
		return fmt.Errorf("could not register agent: %s", clean)
	}

	if _, err := fmt.Fprintf(ptmx, "connect %s\n", id); err != nil {
		return err
	}
	// Note: connmanctl prints its shell prompt before the agent prompt, so we
	// must not treat "connmanctl> " as the end of the connect command here.
	clean, matched, err = waitFor([]string{"Passphrase?", "Hidden SSID name?", "Error"}, 20*time.Second)
	if err != nil {
		return err
	}
	switch matched {
	case "Hidden SSID name?":
		return errors.New("hidden networks aren't supported; connect with connmanctl directly")
	case "Error":
		if line := errorLine(clean); line != "" {
			return errors.New(line)
		}
		return errors.New("connection failed")
	}

	if _, err := ptmx.Write([]byte(passphrase + "\n")); err != nil {
		return err
	}
	clean, matched, err = waitFor([]string{"Connected ", "Error", "Passphrase?"}, 25*time.Second)
	if err != nil {
		return err
	}
	switch matched {
	case "Passphrase?":
		return errors.New("authentication failed (wrong passphrase?)")
	case "Error":
		if line := errorLine(clean); line != "" {
			return errors.New(line)
		}
		return errors.New("connection failed")
	}

	_, _ = ptmx.Write([]byte("quit\n"))
	return nil
}

func errorLine(out string) string {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(line, "connmanctl> "))
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "Error") {
			return line
		}
	}
	return ""
}

func tailString(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}

func haveConnmanctl() error {
	if _, err := exec.LookPath("connmanctl"); err != nil {
		return errors.New("connmanctl not found in PATH")
	}
	return nil
}
