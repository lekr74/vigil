package notifications

import (
	"strings"
	"testing"
	"time"
)

func TestAutodiscoverIndependentSwitchAndConfirmation(t *testing.T) {
	for _, plugin := range []string{"autodiscover", "autodiscover4", "autodiscover6"} {
		t.Run(plugin, func(t *testing.T) {
			f := newExchangeFixture(t)
			f.configure(func(c *ExchangeMonitorConfig) { off := false; c.MonitorOWA = &off })
			a := f.check(plugin, 60)
			owa := f.check("exchange4", 60)
			f.result(owa, nil, "down")
			for i := 0; i < 3; i++ {
				f.result(a, nil, "down")
				f.scan()
				f.scan()
				f.restart()
				if i < 2 && len(f.sender.messages) != 0 {
					t.Fatal("early notification or repeated sample counted")
				}
				f.now = f.now.Add(time.Minute)
			}
			if len(f.sender.messages) != 1 || !strings.Contains(f.last(), "Autodiscover") || strings.Contains(f.last(), "OWA") || strings.Contains(f.last(), "secret response") {
				t.Fatalf("incorrect alert: %v", f.sender.messages)
			}
			f.result(a, nil, "up")
			f.scan()
			if len(f.sender.messages) != 1 {
				t.Fatal("recovery too early")
			}
			f.now = f.now.Add(time.Minute)
			f.result(a, nil, "up")
			f.scan()
			if len(f.sender.messages) != 2 || !strings.Contains(f.last(), "configuration de messagerie reçue à nouveau") {
				t.Fatal("missing confirmed recovery")
			}
		})
	}
}

func TestAutodiscoverDisabledAndSourcesIndependent(t *testing.T) {
	f := newExchangeFixture(t)
	a := f.check("autodiscover4", 60)
	f.configure(func(c *ExchangeMonitorConfig) { off := false; c.MonitorAutodiscover = &off })
	f.result(a, nil, "down")
	f.scan()
	if len(f.sender.messages) != 0 {
		t.Fatal("disabled Autodiscover notified")
	}
	f.configure(func(c *ExchangeMonitorConfig) { on := true; c.MonitorAutodiscover = &on })
	// A second real source cannot resolve the server's failure.
	sentinel := int64(42)
	_, err := f.db.Exec("INSERT INTO sentinels (id,name,display_name,location,username,auth_token,enabled) VALUES (42,'test','test','','admin','fixture-token',1)")
	f.must(err)
	for i := 0; i < 3; i++ {
		f.now = f.now.Add(time.Minute)
		f.result(a, nil, "down")
		f.result(a, &sentinel, "up")
		f.scan()
	}
	if len(f.sender.messages) != 1 || !strings.Contains(f.last(), "Depuis : serveur") {
		t.Fatalf("source alert missing: %v", f.sender.messages)
	}
	f.now = f.now.Add(time.Minute)
	f.result(a, &sentinel, "up")
	f.scan()
	if len(f.sender.messages) != 1 {
		t.Fatal("other source incorrectly recovered the failure")
	}
}

func TestAutodiscoverSMTPHistoryAndGap(t *testing.T) {
	f := newExchangeFixture(t)
	a := f.check("autodiscover4", 60)
	f.sender.fail = true
	for i := 0; i < 3; i++ {
		f.now = f.now.Add(time.Minute)
		f.result(a, nil, "down")
		_ = f.m.scan()
	}
	if len(f.sender.messages) != 1 {
		t.Fatal("missing failed SMTP attempt")
	}
	f.restart()
	for i := 0; i < 2; i++ {
		f.now = f.now.Add(time.Minute)
		f.result(a, nil, "up")
		_ = f.m.scan()
	}
	f.sender.fail = false
	f.scan()
	if !strings.Contains(f.last(), "configuration de messagerie indisponible") || !strings.Contains(f.last(), "configuration de messagerie reçue à nouveau") {
		t.Fatal("SMTP retry lost incident or recovery")
	}
	e := &exchangeObservation{Status: "critical", LastSeen: f.now}
	if confirmAutodiscoverObservation(e, 3, 2, 3*time.Minute, f.now) {
		t.Fatal("first failure confirmed")
	}
	e.LastSeen = f.now.Add(4 * time.Minute)
	if confirmAutodiscoverObservation(e, 3, 2, 3*time.Minute, e.LastSeen) || e.CheckCandidate.Count != 1 {
		t.Fatal("gap did not restart confirmation")
	}
	e.Status = "stale"
	if !confirmAutodiscoverObservation(e, 3, 2, 3*time.Minute, e.LastSeen) || e.CheckCandidate != nil {
		t.Fatal("silence must stay immediate and reset candidate")
	}
}

func TestAutodiscoverAndLegacyOWAPresentation(t *testing.T) {
	for _, tc := range []struct{ label, want string }{
		{"Autodiscover mail.test / autodiscover4 #12 / sentinelle #2", "Autodiscover mail.test (IPv4)"},
		{"Autodiscover mail.test / autodiscover6 #12 / serveur", "Autodiscover mail.test (IPv6)"},
		{"OWA mail.test / exchange4 #12 / serveur", "OWA mail.test (IPv4) : connexion en échec"},
	} {
		title, lines := eventPresentation(exchangePendingEvent{Status: "critical", Label: tc.label})
		if !strings.Contains(title, tc.want) || len(lines) != 1 {
			t.Fatalf("bad presentation %q %v", title, lines)
		}
	}
}

func TestAutodiscoverUsesCheckThresholds(t *testing.T) {
	f := newExchangeFixture(t)
	a := f.check("autodiscover4", 60)
	_, err := f.db.Exec("UPDATE active_checks SET notify_down_threshold=1,notify_up_threshold=1 WHERE id=?", a.ID)
	f.must(err)
	f.result(a, nil, "down")
	f.scan()
	if len(f.sender.messages) != 1 {
		t.Fatal("configured failure threshold ignored")
	}
	f.now = f.now.Add(time.Minute)
	f.result(a, nil, "up")
	f.scan()
	if len(f.sender.messages) != 2 {
		t.Fatal("configured recovery threshold ignored")
	}
}

func TestAutodiscoverDiagnosticWhitelistAndSMTPHistory(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{`{"Stage":"transport","Status":0,"Message":"secret"}`, "Accès HTTPS impossible"},
		{`{"Stage":"authentication","Status":401,"XML":"secret"}`, "Authentification refusée (HTTP 401)"},
		{`{"Stage":"autodiscover","Status":200}`, "Réponse Autodiscover invalide (HTTP 200)"},
	} {
		title, lines := eventPresentation(exchangePendingEvent{Status: "critical", Label: "Autodiscover mail.test / autodiscover4 #1 / serveur", Context: autodiscoverResultContext([]byte(tc.raw))})
		output := title + strings.Join(lines, "\n")
		if !strings.Contains(output, tc.want) || strings.Contains(output, "secret") {
			t.Fatalf("unsafe or missing diagnostic %s", output)
		}
	}
	unsafe := autodiscoverResultContext([]byte(`{"Stage":"secret server body","Status":999,"password":"secret"}`))
	if unsafe.CheckStage != "" || unsafe.HTTPStatus != 0 {
		t.Fatal("nonallowlisted diagnostics persisted")
	}
	f := newExchangeFixture(t)
	a := f.check("autodiscover4", 60)
	f.sender.fail = true
	for i := 0; i < 3; i++ {
		f.now = f.now.Add(time.Minute)
		f.result(a, nil, "down")
		_, err := f.db.Exec("UPDATE active_check_results SET details=? WHERE check_id=?", `{"Stage":"authentication","Status":401,"XML":"private body"}`, a.ID)
		f.must(err)
		_ = f.m.scan()
	}
	f.restart()
	for i := 0; i < 2; i++ {
		f.now = f.now.Add(time.Minute)
		f.result(a, nil, "up")
		_, err := f.db.Exec("UPDATE active_check_results SET details=? WHERE check_id=? AND timestamp=?", `{"Stage":"autodiscover","Status":200}`, a.ID, f.now)
		f.must(err)
		_ = f.m.scan()
	}
	f.sender.fail = false
	f.scan()
	if !strings.Contains(f.last(), "Authentification refusée (HTTP 401)") || !strings.Contains(f.last(), "3 observations distinctes en échec") || !strings.Contains(f.last(), "configuration de messagerie reçue à nouveau") || strings.Contains(f.last(), "private body") || strings.Contains(f.last(), "secret response body") {
		t.Fatalf("historical diagnostic corrupted: %s", f.last())
	}
}
