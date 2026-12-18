package marketdays

import (
	"encoding/json"
	"time"
)

var featureNames = map[string]struct{}{
	"daily_return":    {},
	"abs_return":      {},
	"intraday_range":  {},
	"gap":             {},
	"close_location":  {},
	"relative_volume": {},
	"spread_pct":      {},
}

type ClustersResponse struct {
	Run      *ClusteringRun `json:"run"`
	Clusters []Cluster      `json:"clusters"`
}

type ClusteringRun struct {
	ID        int64           `json:"id"`
	CreatedAt time.Time       `json:"createdAt"`
	Algorithm string          `json:"algorithm"`
	K         int             `json:"k"`
	Features  json.RawMessage `json:"features"`
	Params    json.RawMessage `json:"params"`
	Quality   json.RawMessage `json:"quality"`
}

type Cluster struct {
	ID          int             `json:"id"`
	Label       *string         `json:"label"`
	LabelFa     *string         `json:"labelFa"`
	Description *string         `json:"description"`
	Centroid    json.RawMessage `json:"centroid"`
	Stats       json.RawMessage `json:"stats"`
	ExampleDays json.RawMessage `json:"exampleDays"`
}

type Day struct {
	Underlying           string `json:"underlying"`
	UnderlyingID         int    `json:"-"`
	tradeDate            time.Time
	Date                 string              `json:"date"`
	Open                 *int64              `json:"open"`
	High                 *int64              `json:"high"`
	Low                  *int64              `json:"low"`
	Close                *int64              `json:"close"`
	DailyReturn          *float64            `json:"dailyReturn"`
	AbsReturn            *float64            `json:"absReturn"`
	IntradayRange        *float64            `json:"intradayRange"`
	Gap                  *float64            `json:"gap"`
	CloseLocation        *float64            `json:"closeLocation"`
	RelativeVolume       *float64            `json:"relativeVolume"`
	SpreadPct            *float64            `json:"spreadPct"`
	SpreadSource         *string             `json:"spreadSource"`
	QueueSide            *string             `json:"queueSide"`
	StandardizedPerStock map[string]*float64 `json:"standardizedPerStock"`
	StandardizedGlobal   map[string]*float64 `json:"standardizedGlobal"`
	ClusterID            *int                `json:"clusterId"`
	Label                *string             `json:"label"`
	LabelFa              *string             `json:"labelFa"`
	Description          *string             `json:"description"`
	ClusterStats         json.RawMessage     `json:"clusterStats"`
	ClusterCentroid      json.RawMessage     `json:"clusterCentroid"`
	IsActive             bool                `json:"isActive"`
}

type TimelineResponse struct {
	Items []Day `json:"items"`
	Count int   `json:"count"`
}

type SimilarQuery struct {
	Mode     string
	Features []string
	Scope    string
	Limit    int
}

type SimilarDay struct {
	Underlying    string              `json:"underlying"`
	Date          string              `json:"date"`
	Distance      float64             `json:"distance"`
	Label         *string             `json:"label"`
	FeatureValues map[string]*float64 `json:"featureValues"`
}

type SimilarResponse struct {
	Items []SimilarDay `json:"items"`
	Count int          `json:"count"`
}

type DaysResponse struct {
	Items []Day `json:"items"`
	Count int   `json:"count"`
}
