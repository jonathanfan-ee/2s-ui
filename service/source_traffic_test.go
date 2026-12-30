package service

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"testing"
	"time"

	"github.com/op/go-logging"
	"github.com/shenaba/2s-ui/core"
	"github.com/shenaba/2s-ui/database"
	"github.com/shenaba/2s-ui/database/model"
	"github.com/shenaba/2s-ui/logger"
)

func TestSourceTrafficHistory(t *testing.T) {
	logger.InitLogger(logging.CRITICAL)
	if err := database.InitDB(filepath.Join(t.TempDir(), "history.db")); err != nil {
		t.Fatal(err)
	}
	defer database.CloseDBForTest()
	db := database.GetDB()
	t.Setenv("SUI_SOURCE_IP_TRAFFIC", "1")
	ConfigureSourceTraffic(31, time.UTC)
	defer ConfigureSourceTraffic(0, time.UTC)
	now := time.Now().Truncate(time.Hour).Unix()
	alice := model.Client{Name: "alice", Up: 50, Down: 100, Inbounds: json.RawMessage("[101]")}
	if err := db.Create(&alice).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Client{Name: "bob"}).Error; err != nil {
		t.Fatal(err)
	}
	ip := netip.MustParseAddr("192.0.2.1")
	batch := map[core.SourceKey]core.UserBytes{
		{User: "alice", Hour: now, IP: ip}:            {Up: 10, Down: 20},
		{User: "alice", Hour: now - 3600, IP: ip}:     {Up: 2, Down: 3},
		{User: "alice", Hour: now - 86400*33, IP: ip}: {Up: 100},
		{User: "bob", Hour: now, IP: ip}:              {Up: 123},
	}
	for range 2 {
		if err := persistSources(db, batch); err != nil {
			t.Fatal(err)
		}
	}
	var got model.Client
	if err := db.First(&got, alice.Id).Error; err != nil || got.Up != 50 || got.Down != 100 {
		t.Fatal("quota changed")
	}
	check := func(from int64, cluster bool) SourceReport {
		r, err := SourceHistory("alice", from, now+3600, cluster)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := check(now-3600, false)
	if len(r.Rows) != 1 || r.Rows[0].Up != 24 || r.Rows[0].Down != 46 {
		t.Fatal(r)
	}
	if r = check(now, false); len(r.Rows) != 1 || r.Rows[0].Up != 20 {
		t.Fatal(r)
	}
	if err := DeleteOldSources(31); err != nil {
		t.Fatal(err)
	}
	var n int64
	if db.Model(&model.SourceTraffic{}).Count(&n); n != 3 {
		t.Fatal(n)
	}
	if _, err := SourceHistory("", now, now+3600, false); err == nil {
		t.Fatal("empty client")
	}
	if _, _, err := SourcePeriod("invalid"); err == nil {
		t.Fatal("invalid period")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/app/apiv2/sourceTraffic" || r.URL.Query().Get("name") != "alice" || r.Header.Get("Token") != "token" {
			t.Error("bad request")
		}
		json.NewEncoder(w).Encode(map[string]any{"success": true, "obj": SourceReport{Enabled: true, From: now, Until: now + 3600, Rows: []SourceRow{{Node: "ignored", IP: "2001:db8::2", Up: 100, Down: 101}}}})
	}))
	defer srv.Close()
	node := model.Node{Name: "edge", BaseUrl: srv.URL, WebPath: "/app/", Token: "token", Enable: true}
	if err := db.Create(&node).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Inbound{Id: 101, Tag: "edge-in", NodeId: &node.Id}).Error; err != nil {
		t.Fatal(err)
	}
	if r = check(now, true); len(r.Rows) != 2 || r.Rows[0].Node != "edge" || r.Partial {
		t.Fatal(r)
	}
	srv.Close()
	if r = check(now, true); !r.Partial || len(r.Missing) != 1 || len(r.Rows) != 1 {
		t.Fatal(r)
	}
	ConfigureSourceTraffic(0, time.UTC)
	if r = check(now, false); r.Enabled || len(r.Rows) != 0 {
		t.Fatal("disabled reporting")
	}
}
