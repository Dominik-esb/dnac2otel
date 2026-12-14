// Package clienthealth exports the overall client health
// (GET /dna/intent/api/v1/client-health).
package clienthealth

import (
	"context"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"

	"github.com/Dominik-esb/dnac2otel/internal/api"
	"github.com/Dominik-esb/dnac2otel/internal/collector"
	"github.com/Dominik-esb/dnac2otel/internal/snapshot"
)

// Collector is the client_health collector.
type Collector struct{}

// Name implements collector.Collector.
func (Collector) Name() string { return "client_health" }

const (
	mScore    = "dnac_client_health_score_percent"
	mClients  = "dnac_client_health_clients"
	mUnique   = "dnac_client_health_unique_clients"
	mMaint    = "dnac_client_health_maintenance_affected_clients"
	mCategory = "dnac_client_health_category_clients"
	unit      = "{client}"
)

// Collect implements collector.Collector.
func (Collector) Collect(ctx context.Context, env *collector.Env, s *snapshot.Snapshot) error {
	var ch api.ClientHealth
	q := map[string][]string{"timestamp": {strconv.FormatInt(time.Now().UnixMilli(), 10)}}
	if err := env.Client.Get(ctx, api.PathClientHealth, q, &ch); err != nil {
		return err
	}
	for _, site := range ch.Response {
		for _, sd := range site.ScoreDetail {
			if !strings.EqualFold(sd.ScoreCategory.ScoreCategory, "CLIENT_TYPE") {
				continue
			}
			typ := attribute.String("type", collector.Label(sd.ScoreCategory.Value))
			if sd.ScoreValue != nil && *sd.ScoreValue >= 0 {
				s.Set(mScore, "Client health score: percentage of clients in good health.", "%", *sd.ScoreValue, typ)
			}
			if sd.ClientCount != nil {
				s.Set(mClients, "Clients known to client health, by type.", unit, float64(*sd.ClientCount), typ)
			}
			if sd.ClientUniqueCount != nil {
				s.Set(mUnique, "Unique clients known to client health, by type.", unit, float64(*sd.ClientUniqueCount), typ)
			}
			if sd.MaintenanceAffectedClientCount != nil {
				s.Set(mMaint, "Clients affected by devices in maintenance mode.", unit, float64(*sd.MaintenanceAffectedClientCount), typ)
			}
			for _, sl := range sd.ScoreList {
				if sl.ClientCount == nil {
					continue
				}
				s.Set(mCategory, "Clients by type and health score category (poor, fair, good, idle, nodata, new).", unit,
					float64(*sl.ClientCount), typ, attribute.String("category", collector.Label(sl.ScoreCategory.Value)))
			}
		}
	}
	return nil
}
