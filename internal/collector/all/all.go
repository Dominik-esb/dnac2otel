// Package all lists every collector.
package all

import (
	"github.com/Dominik-esb/dnac2otel/internal/collector"
	"github.com/Dominik-esb/dnac2otel/internal/collector/applications"
	"github.com/Dominik-esb/dnac2otel/internal/collector/clienthealth"
	"github.com/Dominik-esb/dnac2otel/internal/collector/clients"
	"github.com/Dominik-esb/dnac2otel/internal/collector/devices"
	"github.com/Dominik-esb/dnac2otel/internal/collector/fabric"
	"github.com/Dominik-esb/dnac2otel/internal/collector/interfaces"
	"github.com/Dominik-esb/dnac2otel/internal/collector/inventory"
	"github.com/Dominik-esb/dnac2otel/internal/collector/issues"
	"github.com/Dominik-esb/dnac2otel/internal/collector/networkhealth"
	"github.com/Dominik-esb/dnac2otel/internal/collector/services"
	"github.com/Dominik-esb/dnac2otel/internal/collector/sitehealth"
	"github.com/Dominik-esb/dnac2otel/internal/collector/system"
)

// Collectors returns one instance of every collector. site_health and devices
// come first so that applications and interfaces can reuse what they learn.
func Collectors() []collector.Collector {
	return []collector.Collector{
		sitehealth.Collector{},
		devices.Collector{},
		networkhealth.Collector{},
		clienthealth.Collector{},
		clients.Collector{},
		interfaces.Collector{},
		issues.Collector{},
		services.Collector{},
		system.Collector{},
		inventory.Collector{},
		fabric.Collector{},
		applications.Collector{},
	}
}
