package api

import (
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shenaba/2s-ui/service"
)

// Only the authenticated web panel fans out. A token query is always local.
func getSourceTraffic(c *gin.Context, cluster bool) {
	c.Header("Cache-Control", "private, no-store")
	var from, until int64
	if cluster {
		var err error
		from, until, err = service.SourcePeriod(c.DefaultQuery("period", "month"))
		if err != nil {
			jsonObj(c, nil, err)
			return
		}
	} else {
		start, err := time.Parse(time.RFC3339, c.Query("from"))
		if err != nil {
			jsonObj(c, nil, err)
			return
		}
		end, err := time.Parse(time.RFC3339, c.Query("until"))
		if err != nil {
			jsonObj(c, nil, err)
			return
		}
		from, until = start.Unix(), end.Unix()
	}
	obj, err := service.SourceHistory(c.Query("name"), from, until, cluster)
	jsonObj(c, obj, err)
}
