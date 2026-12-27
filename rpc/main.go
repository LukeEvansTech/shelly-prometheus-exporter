package rpc

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"strings"
	"sync"
	"time"

	"github.com/LukeEvansTech/shelly-prometheus-exporter/client"
	CoverGetStatus "github.com/LukeEvansTech/shelly-prometheus-exporter/rpc/Cover.GetStatus"
	ShellyGetConfig "github.com/LukeEvansTech/shelly-prometheus-exporter/rpc/Shelly.GetConfig"
	ShellyGetDeviceInfo "github.com/LukeEvansTech/shelly-prometheus-exporter/rpc/Shelly.GetDeviceInfo"
	ShellyGetStatus "github.com/LukeEvansTech/shelly-prometheus-exporter/rpc/Shelly.GetStatus"
	SwitchGetConfig "github.com/LukeEvansTech/shelly-prometheus-exporter/rpc/Switch.GetConfig"
	SwitchGetStatus "github.com/LukeEvansTech/shelly-prometheus-exporter/rpc/Switch.GetStatus"
	WiFiGetStatus "github.com/LukeEvansTech/shelly-prometheus-exporter/rpc/WiFi.GetStatus"
)

// DeviceManager manages registered devices. macs holds the host each MAC is
// pinned to. It lives in memory only, so a restart clears the pins.
type DeviceManager struct {
	mu      sync.Mutex
	devices map[string]context.CancelFunc
	macs    map[string]string
}

// NewDeviceManager creates a new DeviceManager.
func NewDeviceManager() *DeviceManager {
	return &DeviceManager{
		devices: make(map[string]context.CancelFunc),
		macs:    make(map[string]string),
	}
}

// RegisterDevice registers a device and starts its metrics update loop.
func (dm *DeviceManager) RegisterDevice(device *DeviceConfig, updateInterval time.Duration) {
	dm.mu.Lock()
	defer dm.mu.Unlock()

	if _, exists := dm.devices[device.Host]; exists {
		slog.Warn("Device already registered", slog.String("host", device.Host))
		return
	}

	slog.Info("Registering new device", slog.String("host", device.Host))

	apiClient := client.NewAPIClient(device.Host, device.Username, device.Password, 10*time.Second)
	apiClient.ExpectedDeviceID = device.ExpectedDeviceID
	ctx, cancel := context.WithCancel(context.Background())

	// Save the cancel function to stop the goroutine later.
	dm.devices[device.Host] = cancel

	// Start fetching metrics periodically
	go func() {
		// Off the caller's goroutine, so a silent device cannot hold up the HTTP
		// server. A device that is down now is identified on a later tick.
		identified := dm.identify(apiClient, device) == nil

		ticker := time.NewTicker(updateInterval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				slog.Info("Stopping metrics update loop", slog.String("host", device.Host))
				return
			case <-ticker.C:
				// select picks at random when a tick and the cancel are both ready.
				if ctx.Err() != nil {
					return
				}
				if !identified {
					if dm.identify(apiClient, device) != nil {
						continue
					}
					identified = true
				}
				err := fetchAndUpdateMetrics(apiClient, device)
				if err != nil {
					slog.Error("Error fetching metrics", slog.Any("error", err), slog.String("host", device.Host))
				}
			}
		}
	}()
}

// identify reads what the device is and which components it has. It logs a
// failure itself, since both callers just try again on the next tick.
func (dm *DeviceManager) identify(apiClient *client.APIClient, device *DeviceConfig) error {
	info, err := ShellyGetDeviceInfo.FetchDeviceInfo(apiClient)
	if err != nil {
		slog.Error("Failed to identify device (unreachable), will retry", slog.Any("error", err), slog.String("host", device.Host))
		return err
	}

	if err := dm.pinMac(device, info.Mac); err != nil {
		slog.Error("Device identity refused, will retry", slog.Any("error", err), slog.String("host", device.Host))
		return err
	}
	info.Mac = device.Mac
	ShellyGetDeviceInfo.ExportDeviceInfo(info)

	// Discover available components from Shelly.GetStatus keys
	switchIDs, coverIDs, err := apiClient.DiscoverComponents(device.Mac)
	if err != nil {
		slog.Error("Failed to discover components, will retry", slog.Any("error", err), slog.String("host", device.Host))
		return err
	}

	device.Type = info.App
	device.Profile = info.Profile
	device.SwitchIDs = switchIDs
	device.CoverIDs = coverIDs
	return nil
}

// pinMac keeps the first MAC a host reports as device.Mac. Later replies must
// carry the same one, and each MAC belongs to one host only.
func (dm *DeviceManager) pinMac(device *DeviceConfig, mac string) error {
	if device.Mac != "" {
		return client.CheckMac(device.Mac, mac)
	}
	if mac == "" {
		return errors.New("the device reported no MAC")
	}
	// Allow up to six hex pairs with separators. Keep device input out of errors.
	if len(mac) > 17 {
		return errors.New("the device reported an oversized MAC")
	}

	dm.mu.Lock()
	defer dm.mu.Unlock()

	label := mac
	mac = strings.ToLower(mac)
	if host, pinned := dm.macs[mac]; pinned && host != device.Host {
		return fmt.Errorf("the reported MAC is already pinned to host %s", host)
	}
	dm.macs[mac] = device.Host
	device.Mac = label
	return nil
}

// DeregisterDevice stops the metrics update loop for a device and frees its MAC.
func (dm *DeviceManager) DeregisterDevice(host string) {
	dm.mu.Lock()
	defer dm.mu.Unlock()

	cancel, exists := dm.devices[host]
	if !exists {
		slog.Warn("Device not found", slog.String("host", host))
		return
	}

	// Call the cancel function to stop the loop.
	cancel()
	delete(dm.devices, host)
	maps.DeleteFunc(dm.macs, func(_, owner string) bool { return owner == host })
	slog.Info("Device deregistered", slog.String("host", host))
}

// DeregisterAll stops all metrics update loops and clears the device list.
func (dm *DeviceManager) DeregisterAll() {
	dm.mu.Lock()
	defer dm.mu.Unlock()

	for host, cancel := range dm.devices {
		slog.Info("Deregistering device", slog.String("host", host))
		cancel()
	}
	dm.devices = make(map[string]context.CancelFunc)
	dm.macs = make(map[string]string)
	slog.Info("All devices deregistered")
}

// fetchAndUpdateMetrics fetches data from the API and updates Prometheus metrics.
func fetchAndUpdateMetrics(apiClient *client.APIClient, device *DeviceConfig) error {
	slog.Info("Fetching and updating metrics")

	err := ShellyGetDeviceInfo.UpdateShellyGetDeviceInfoMetrics(apiClient, device.Mac)
	if err != nil {
		return fmt.Errorf("failed to update device information metrics: %w", err)
	}

	err = ShellyGetStatus.UpdateShellyStatusMetrics(apiClient, device.Mac)
	if err != nil {
		return fmt.Errorf("failed to update device information metrics: %w", err)
	}

	err = ShellyGetConfig.UpdateShellyGetConfigMetrics(apiClient, device.Mac)
	if err != nil {
		return fmt.Errorf("failed to update config metrics: %w", err)
	}

	slog.Debug("Device type:", slog.String("type", device.Type))

	for _, switchID := range device.SwitchIDs {
		if err := SwitchGetStatus.UpdateSwitchGetStatusMetrics(apiClient, switchID, device.Mac); err != nil {
			return fmt.Errorf("failed to update switch %d status metrics: %w", switchID, err)
		}
		if err := SwitchGetConfig.UpdateSwitchGetConfigMetrics(apiClient, switchID, device.Mac); err != nil {
			return fmt.Errorf("failed to update switch %d config metrics: %w", switchID, err)
		}
	}

	for _, coverID := range device.CoverIDs {
		if err := CoverGetStatus.UpdateCoverGetStatusMetrics(apiClient, coverID, device.Mac); err != nil {
			return fmt.Errorf("failed to update cover %d metrics: %w", coverID, err)
		}
	}

	if err := WiFiGetStatus.UpdateWiFiGetStatusMetrics(apiClient, device.Mac); err != nil {
		return fmt.Errorf("failed to update wifi metrics: %w", err)
	}

	slog.Info("Successfully updated metrics")
	return nil
}
