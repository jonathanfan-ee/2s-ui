package model

// SourceTraffic is node-local. A client recreated under the same subscription
// name must not inherit another account's source history.
type SourceTraffic struct {
	ClientID uint   `gorm:"primaryKey;autoIncrement:false"`
	Hour     int64  `gorm:"primaryKey;index"`
	IP       string `gorm:"primaryKey"`
	Up       int64
	Down     int64
}

func (SourceTraffic) TableName() string { return "source_traffic" }
