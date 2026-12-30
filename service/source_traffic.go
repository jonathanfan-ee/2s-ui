package service

import (
	"encoding/json"
	"errors"
	"net/netip"
	"net/url"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/shenaba/2s-ui/core"
	"github.com/shenaba/2s-ui/database"
	"github.com/shenaba/2s-ui/database/model"
	"github.com/shenaba/2s-ui/logger"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Keep diagnostic retries separate: a failed source write must never replay
// billable traffic or roll back a quota update.
var sourceState struct {
	sync.Mutex
	pending map[core.SourceKey]core.UserBytes
	loc     *time.Location
	days    int
}

func ConfigureSourceTraffic(age int, loc *time.Location) {
	sourceState.Lock()
	defer sourceState.Unlock()
	sourceState.loc = loc
	sourceState.days = min(age, 31)
	enabled := age > 0 && os.Getenv("SUI_SOURCE_IP_TRAFFIC") == "1"
	core.EnableSourceTraffic(enabled)
	if !enabled {
		sourceState.pending = nil
	}
}

func FlushSourceTraffic() error {
	sourceState.Lock()
	defer sourceState.Unlock()
	got, overflow := core.DrainSourceTraffic()
	if overflow {
		logger.Warning("source traffic: interval capacity exceeded; partial results")
	}
	if len(sourceState.pending) == 0 {
		sourceState.pending = got
	} else {
		for k, v := range got {
			old, exists := sourceState.pending[k]
			if !exists && len(sourceState.pending) >= 32768 {
				logger.Warning("source traffic: retry capacity exceeded")
				break
			}
			sourceState.pending[k] = core.UserBytes{Up: old.Up + v.Up, Down: old.Down + v.Down}
		}
	}
	if len(sourceState.pending) == 0 {
		return nil
	}
	if err := persistSources(database.GetDB(), sourceState.pending); err != nil {
		return err
	}
	sourceState.pending = nil
	return nil
}

func persistSources(db *gorm.DB, batch map[core.SourceKey]core.UserBytes) error {
	keys := make(map[string]uint)
	var users []string
	for k := range batch {
		if _, ok := keys[k.User]; !ok {
			users = append(users, k.User)
			keys[k.User] = 0
		}
	}
	return db.Transaction(func(tx *gorm.DB) error {
		for len(users) > 0 {
			var clients []model.Client
			count := min(len(users), 400)
			if err := tx.Select("id", "name").Where("name IN ?", users[:count]).Find(&clients).Error; err != nil {
				return err
			}
			for _, c := range clients {
				keys[c.Name] = c.Id
			}
			users = users[count:]
		}
		rows := make([]model.SourceTraffic, 0, len(batch))
		for k, b := range batch {
			if id := keys[k.User]; id != 0 {
				rows = append(rows, model.SourceTraffic{ClientID: id, Hour: k.Hour, IP: k.IP.String(), Up: b.Up, Down: b.Down})
			}
		}
		if len(rows) == 0 {
			return nil
		}
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "client_id"}, {Name: "hour"}, {Name: "ip"}},
			DoUpdates: clause.Assignments(map[string]any{"up": gorm.Expr("source_traffic.up + excluded.up"), "down": gorm.Expr("source_traffic.down + excluded.down")}),
		}).CreateInBatches(&rows, 150).Error
	})
}

func DeleteOldSources(age int) error {
	cutoff := time.Now().AddDate(0, 0, -min(age, 31)).Unix()
	db := database.GetDB()
	for {
		res := db.Exec("DELETE FROM source_traffic WHERE rowid IN (SELECT rowid FROM source_traffic WHERE hour < ? LIMIT 5000)", cutoff)
		if res.Error != nil || res.RowsAffected < 5000 {
			return res.Error
		}
	}
}

type SourceRow struct {
	Node string `json:"node"`
	IP   string `json:"ip"`
	Up   int64  `json:"up"`
	Down int64  `json:"down"`
}
type SourceReport struct {
	Enabled bool        `json:"enabled"`
	Rows    []SourceRow `json:"rows"`
	Partial bool        `json:"partial"`
	Missing []string    `json:"missing,omitempty"`
	From    int64       `json:"from"`
	Until   int64       `json:"until"`
}

const maxSourceRows = 500

// Calendar boundaries use the panel's timezone. Only whole-hour buckets are
// stored. Send the same absolute bounds to every node, including offline users.
func SourcePeriod(period string) (int64, int64, error) {
	sourceState.Lock()
	loc := sourceState.loc
	sourceState.Unlock()
	if loc == nil {
		loc = time.Local
	}
	now := time.Now().In(loc)
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc)
	end := start.AddDate(0, 1, 0)
	switch period {
	case "month":
	case "previous":
		end = start
		start = start.AddDate(0, -1, 0)
	default:
		d, err := time.ParseInLocation("2006-01-02", period, loc)
		if err != nil {
			return 0, 0, errors.New("invalid day")
		}
		start = d
		end = d.AddDate(0, 0, 1)
	}
	return start.Unix(), end.Unix(), nil
}

func SourceHistory(name string, from, until int64, cluster bool) (SourceReport, error) {
	out := SourceReport{Rows: []SourceRow{}, From: from, Until: until, Enabled: core.SourceTrafficEnabled()}
	if name == "" || from <= 0 || until <= from || until-from > 32*86400 {
		return out, errors.New("invalid source traffic query")
	}
	if !out.Enabled {
		return out, nil
	}
	db := database.GetDB()
	var client model.Client
	if err := db.Select("id", "inbounds").Where("name = ?", name).First(&client).Error; err != nil {
		return out, errors.New("unknown client")
	}
	sourceState.Lock()
	days := sourceState.days
	sourceState.Unlock()
	earliest := time.Now().AddDate(0, 0, -days).Unix()
	if from < earliest {
		out.Partial = true
	}
	err := db.Model(&model.SourceTraffic{}).Select("ip, SUM(up) as up, SUM(down) as down").Where("client_id=? AND hour>=? AND hour<?", client.Id, max(from, earliest), until).Group("ip").Order("SUM(up+down) DESC, ip").Limit(maxSourceRows + 1).Scan(&out.Rows).Error
	if err != nil {
		return out, err
	}
	if len(out.Rows) > maxSourceRows {
		out.Partial = true
		out.Rows = out.Rows[:maxSourceRows]
	}
	if !cluster {
		return out, nil
	}
	var ids []uint
	if len(client.Inbounds) > 0 {
		if err = json.Unmarshal(client.Inbounds, &ids); err != nil {
			return out, err
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	var nodes []*model.Node
	assigned := db.Model(&model.Inbound{}).Select("node_id").Where("id IN ? AND node_id IS NOT NULL", ids)
	if err = db.Where("enable = ? AND id IN (?)", true, assigned).Find(&nodes).Error; err != nil {
		return out, err
	}
	var ns NodeService
	q := url.Values{"name": {name}, "from": {time.Unix(from, 0).Format(time.RFC3339)}, "until": {time.Unix(until, 0).Format(time.RFC3339)}}
	failed := eachNode(nodes, func(n *model.Node) (SourceReport, error) {
		raw, err := ns.nodeGet(n, nodeHTTPClient(n), "sourceTraffic", q)
		var r SourceReport
		if err != nil || json.Unmarshal(raw, &r) != nil || !r.Enabled || r.From != from || r.Until != until || r.Rows == nil || len(r.Rows) > maxSourceRows {
			return r, errors.New("source data unavailable")
		}
		for _, row := range r.Rows {
			if _, err := netip.ParseAddr(row.IP); err != nil || row.Up < 0 || row.Down < 0 {
				return r, errors.New("invalid source data")
			}
		}
		return r, nil
	}, func(n *model.Node, r SourceReport) {
		for _, row := range r.Rows {
			row.Node = n.Name
			out.Rows = append(out.Rows, row)
		}
		out.Partial = out.Partial || r.Partial
	})
	for n := range failed {
		out.Missing = append(out.Missing, n)
		out.Partial = true
	}
	sort.Strings(out.Missing)
	sort.SliceStable(out.Rows, func(i, j int) bool { a, b := out.Rows[i], out.Rows[j]; return a.Up+a.Down > b.Up+b.Down })
	return out, nil
}
