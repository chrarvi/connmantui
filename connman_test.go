package main

import "testing"

func TestParseServices(t *testing.T) {
	out := `*AO HomeWifi             wifi_aabbccddeeff_486f6d6557696669_managed_psk
*   office-vpn           vpn_010_020_030_040
    GuestNetwork         wifi_aabbccddeeff_47756573744e6574776f726b_managed_psk
                         wifi_aabbccddeeff_hidden_managed_psk
    My Cafe WiFi         wifi_aabbccddeeff_4d7920436166652057694669_none
`
	svcs := parseServices(out)
	if len(svcs) != 5 {
		t.Fatalf("got %d services, want 5", len(svcs))
	}

	s := svcs[0]
	if s.ID != "wifi_aabbccddeeff_486f6d6557696669_managed_psk" || s.Name != "HomeWifi" || s.Type != "wifi" {
		t.Errorf("unexpected first service: %+v", s)
	}
	if !s.Favorite || !s.AutoConnect || !s.Online {
		t.Errorf("flags not parsed: %+v", s)
	}

	if s := svcs[1]; s.Name != "office-vpn" || s.Type != "vpn" || !s.Favorite || s.AutoConnect || s.Online {
		t.Errorf("unexpected vpn service: %+v", s)
	}
	if s := svcs[2]; s.Name != "GuestNetwork" || s.Favorite || s.AutoConnect || s.Online {
		t.Errorf("unexpected idle service: %+v", s)
	}
	if s := svcs[3]; s.Name != "" || s.DisplayName() != "(hidden)" {
		t.Errorf("unexpected hidden service: %+v", s)
	}
	if s := svcs[4]; s.Name != "My Cafe WiFi" || s.Type != "wifi" {
		t.Errorf("name with spaces not parsed: %+v", s)
	}
}

func TestParseTechnologies(t *testing.T) {
	out := `/net/connman/technology/p2p
  Name = P2P
  Type = p2p
  Powered = False
  Connected = False
  Tethering = False
/net/connman/technology/wifi
  Name = WiFi
  Type = wifi
  Powered = True
  Connected = True
/net/connman/technology/ethernet
  Name = Ethernet
  Type = ethernet
  Powered = True
  Connected = False
`
	techs := parseTechnologies(out)
	if len(techs) != 3 {
		t.Fatalf("got %d technologies, want 3", len(techs))
	}
	if techs[0].Type != "p2p" || techs[0].Powered {
		t.Errorf("unexpected p2p: %+v", techs[0])
	}
	if techs[1].Type != "wifi" || !techs[1].Powered || !techs[1].Connected || techs[1].Name != "WiFi" {
		t.Errorf("unexpected wifi: %+v", techs[1])
	}
	if techs[2].Type != "ethernet" || !techs[2].Powered || techs[2].Connected {
		t.Errorf("unexpected ethernet: %+v", techs[2])
	}
}

func TestParseState(t *testing.T) {
	state, offline := parseState("  State = online\n  OfflineMode = True\n  SessionMode = False\n")
	if state != "online" || !offline {
		t.Errorf("got state=%q offline=%v", state, offline)
	}
}

func TestStripANSI(t *testing.T) {
	in := "\x1b[?2004hconnmanctl> \x1b[KPassphrase? "
	want := "connmanctl> Passphrase? "
	if got := stripANSI(in); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestNeedsPassphrase(t *testing.T) {
	if !(Service{ID: "wifi_aabbccddeeff_managed_psk"}).NeedsPassphrase() {
		t.Error("psk service should need passphrase")
	}
	if (Service{ID: "wifi_aabbccddeeff_none"}).NeedsPassphrase() {
		t.Error("open service should not need passphrase")
	}
}
