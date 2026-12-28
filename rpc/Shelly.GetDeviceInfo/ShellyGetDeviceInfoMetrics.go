package ShellyGetDeviceInfo

import (
	"context"
	"fmt"

	"github.com/LukeEvansTech/shelly-prometheus-exporter/client"
	"github.com/LukeEvansTech/shelly-prometheus-exporter/labelset"
	"github.com/prometheus/client_golang/prometheus"
)

type ShellyGetDeviceInfoMetrics struct {
	DeviceInfo  *labelset.Gauge
	HostInfo    *prometheus.GaugeVec
	AuthEnabled *prometheus.GaugeVec
}

var metrics *ShellyGetDeviceInfoMetrics

func RegisterShellyGetDeviceInfoMetrics() {
	metrics = &ShellyGetDeviceInfoMetrics{
		DeviceInfo: labelset.New(prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "shelly",
			Subsystem: "device",
			Name:      "info",
			Help:      "Static device information exposed as labels (model, firmware version, app).",
		}, []string{"device_name", "device_id", "device_mac", "model", "fw_version", "app"})),
		HostInfo: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "shelly",
			Subsystem: "device",
			Name:      "host_info",
			Help:      "Configured host each device is polled through, exposed as labels.",
		}, []string{"device_mac", "device_host"}),
		AuthEnabled: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "shelly",
			Subsystem: "device",
			Name:      "auth",
			Help:      "Indicates if authentication is enabled on the device.",
		}, []string{"device_mac"}),
	}

	prometheus.MustRegister(
		metrics.AuthEnabled,
		metrics.DeviceInfo,
		metrics.HostInfo,
	)
}

// FetchDeviceInfo asks a device what it is, without exporting the answer. The
// caller uses the returned value for this device's identity: every device's
// goroutine shares this package, so state kept here would belong to whichever
// device answered last.
func FetchDeviceInfo(ctx context.Context, apiClient *client.APIClient) (client.ShellyGetDeviceInfoResponse, error) {
	var info client.ShellyGetDeviceInfoResponse
	err := apiClient.FetchData(ctx, "/rpc/Shelly.GetDeviceInfo", &info)
	if err != nil {
		return info, fmt.Errorf("error fetching config: %w", err)
	}

	return info, nil
}

// ExportDeviceInfo updates the metrics from info, whose MAC the caller has
// checked.
func ExportDeviceInfo(info client.ShellyGetDeviceInfoResponse) {
	metrics.UpdateMetrics(info)
}

// ExportDeviceHost pairs deviceMac, which the caller has checked, with the
// configured host the device is polled through. A host has one series at most.
func ExportDeviceHost(deviceMac, host string) {
	RemoveDeviceHost(host)
	metrics.HostInfo.WithLabelValues(deviceMac, host).Set(1)
}

// RemoveDeviceHost drops the series of a host that is no longer polled.
func RemoveDeviceHost(host string) {
	metrics.HostInfo.DeletePartialMatch(prometheus.Labels{"device_host": host})
}

// UpdateShellyGetDeviceInfoMetrics fetches device info and exports it only if
// it carries deviceMac.
func UpdateShellyGetDeviceInfoMetrics(ctx context.Context, apiClient *client.APIClient, deviceMac string) error {
	info, err := FetchDeviceInfo(ctx, apiClient)
	if err != nil {
		return err
	}

	if err := client.CheckMac(deviceMac, info.Mac); err != nil {
		return err
	}

	info.Mac = deviceMac
	ExportDeviceInfo(info)

	return nil
}

func (m *ShellyGetDeviceInfoMetrics) UpdateMetrics(info client.ShellyGetDeviceInfoResponse) {
	m.DeviceInfo.Set(info.Mac, 1, info.Name, info.ID, info.Mac, info.Model, info.FwID, info.App)
	m.AuthEnabled.WithLabelValues(info.Mac).Set(boolToFloat64(info.AuthEn))
}

func boolToFloat64(b bool) float64 {
	if b {
		return 1
	}
	return 0
}
