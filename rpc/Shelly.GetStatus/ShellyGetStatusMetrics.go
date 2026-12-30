package ShellyGetStatus

import (
	"context"
	"fmt"

	"github.com/LukeEvansTech/shelly-prometheus-exporter/client"
	"github.com/LukeEvansTech/shelly-prometheus-exporter/labelset"
	"github.com/prometheus/client_golang/prometheus"
)

type ShellyGetStatusMetrics struct {
	Uptime   *prometheus.GaugeVec
	RAM      *prometheus.GaugeVec
	FS       *prometheus.GaugeVec
	WIFIRSSI *labelset.Gauge
}

var metrics *ShellyGetStatusMetrics

func RegisterShellyGetStatusMetrics() {
	metrics = &ShellyGetStatusMetrics{
		Uptime: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "shelly",
			Subsystem: "system",
			Name:      "uptime",
			Help:      "System uptime in seconds",
		}, []string{"device_mac"}),
		RAM: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "shelly",
			Subsystem: "system",
			Name:      "ram",
			Help:      "RAM sizes free and used in bytes",
		}, []string{"device_mac", "kind"}),
		FS: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "shelly",
			Subsystem: "system",
			Name:      "fs",
			Help:      "FS sizes free and used in bytes",
		}, []string{"device_mac", "kind"}),
		WIFIRSSI: labelset.New(prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "shelly",
			Subsystem: "system",
			Name:      "wifi_rssi",
			Help:      "Wi-Fi RSSI signal strength in dBm",
		}, []string{"device_mac", "ssid", "sta_ip"})),
	}

	prometheus.MustRegister(
		metrics.Uptime,
		metrics.FS,
		metrics.RAM,
		metrics.WIFIRSSI,
	)
}

// UpdateShellyStatusMetrics exports the reply only if it carries deviceMac. It
// returns the switch and cover components the device has now.
func UpdateShellyStatusMetrics(ctx context.Context, apiClient *client.APIClient, deviceMac string) (switchIDs, coverIDs []int, err error) {
	var config client.ShellyGetStatusResponse
	err = apiClient.FetchData(ctx, "/rpc/Shelly.GetStatus", &config)
	if err != nil {
		return nil, nil, fmt.Errorf("error fetching config: %w", err)
	}

	if err := client.CheckMac(deviceMac, config.Sys.MAC); err != nil {
		return nil, nil, err
	}

	config.Sys.MAC = deviceMac
	metrics.UpdateMetrics(config)

	return config.SwitchIDs, config.CoverIDs, nil
}

func (m *ShellyGetStatusMetrics) UpdateMetrics(status client.ShellyGetStatusResponse) {
	deviceMAC := status.Sys.MAC

	m.Uptime.WithLabelValues(deviceMAC).Set(float64(status.Sys.Uptime))
	m.RAM.WithLabelValues(deviceMAC, "free").Set(float64(status.Sys.RAMFree))
	m.RAM.WithLabelValues(deviceMAC, "max").Set(float64(status.Sys.RAMSize))
	m.FS.WithLabelValues(deviceMAC, "free").Set(float64(status.Sys.FSFree))
	m.FS.WithLabelValues(deviceMAC, "max").Set(float64(status.Sys.FSSize))
	m.WIFIRSSI.Set(deviceMAC, float64(status.Wifi.RSSI), deviceMAC, deref(status.Wifi.SSID), deref(status.Wifi.StaIP))
}

// deref reads an optional string field; a device with no Wi-Fi connection
// reports null for these, and dereferencing that would panic the exporter.
func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
