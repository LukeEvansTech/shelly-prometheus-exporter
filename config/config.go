package config

import (
	"flag"
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

type YamlConfig struct {
	ListenAddress string `yaml:"listenAddress"`
	Debug         bool   `yaml:"debug"`
	// DeviceUpdateInterval is a number of SECONDS, which is why it is an int
	// and not a time.Duration. It was a time.Duration, and the ticker then
	// multiplied it by time.Second to compensate -- correct only because
	// yaml.v2 decoded a bare integer into a Duration as a raw nanosecond
	// count. The trap was that yaml.v2 *also* accepted a duration string for a
	// Duration field, so the natural `deviceUpdateInterval: 30s` decoded to
	// 30s and was then multiplied to 3e19ns, overflowing int64 into a
	// negative interval and panicking time.NewTicker. As an int, that input
	// is a clean decode error instead.
	DeviceUpdateInterval int                `yaml:"deviceUpdateInterval"`
	Devices              []DeviceYamlConfig `yaml:"devices"`
}

type DeviceYamlConfig struct {
	// ExpectedDeviceID is optional for manually maintained inventories.
	ExpectedDeviceID string `yaml:"expectedDeviceID"`

	Host     string `yaml:"host"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

// NewConfig returns a new decoded Config struct
func NewConfig(configPath string) (*YamlConfig, error) {
	// Create config structure with the defaults the README documents; the
	// decoder leaves a field alone when its key is absent.
	config := &YamlConfig{ListenAddress: ":8080", DeviceUpdateInterval: 30}

	// Open config file.
	// gosec G304: the path is the operator-supplied -config flag. Reading an
	// arbitrary operator-chosen file is the entire purpose of the flag, so
	// there is no untrusted input here to constrain.
	file, err := os.Open(configPath) // #nosec G304
	if err != nil {
		return nil, err
	}
	// The file is opened read-only and fully consumed by the decoder below,
	// so a Close error carries no information the caller can act on.
	defer func() { _ = file.Close() }()

	// Init new YAML decode
	d := yaml.NewDecoder(file)

	// Start YAML decoding from file
	if err := d.Decode(&config); err != nil {
		return nil, err
	}

	// time.NewTicker panics on an interval that is not positive.
	if config.DeviceUpdateInterval <= 0 {
		return nil, fmt.Errorf("deviceUpdateInterval must be at least 1 second, got %d", config.DeviceUpdateInterval)
	}

	ids := make(map[string]string, len(config.Devices))
	for _, device := range config.Devices {
		if id, seen := ids[device.Host]; seen && device.ExpectedDeviceID != id {
			return nil, fmt.Errorf("conflicting expectedDeviceID values for one device address")
		}
		ids[device.Host] = device.ExpectedDeviceID
	}

	applyCredentialDefaults(config)
	return config, nil
}

// applyCredentialDefaults fills empty per-device credentials from the global
// SHELLY_USERNAME / SHELLY_PASSWORD environment variables. This lets the
// operator-rendered config carry host and identity while one shared admin password is
// supplied via the environment. A device that ends up with a password but no
// username defaults to "admin" (the Shelly Gen2 account). Explicit per-device
// values in the config file always win.
func applyCredentialDefaults(cfg *YamlConfig) {
	envUser := os.Getenv("SHELLY_USERNAME")
	envPass := os.Getenv("SHELLY_PASSWORD")
	for i := range cfg.Devices {
		d := &cfg.Devices[i]
		if d.Password == "" {
			d.Password = envPass
		}
		if d.Username == "" {
			switch {
			case envUser != "":
				d.Username = envUser
			case d.Password != "":
				d.Username = "admin"
			}
		}
	}
}

// ParseFlags will create and parse the CLI flags
// and return the path to be used elsewhere
func ParseFlags() (string, error) {
	// String that contains the configured configuration path
	var configPath string

	// Set up a CLI flag called "-config" to allow users
	// to supply the configuration file
	flag.StringVar(&configPath, "config", "./config.yml", "path to config file")

	// Actually parse the flags
	flag.Parse()

	// Validate the path first
	if err := ValidateConfigPath(configPath); err != nil {
		return "", err
	}

	// Return the configuration path
	return configPath, nil
}

// ValidateConfigPath just makes sure, that the path provided is a file,
// that can be read
func ValidateConfigPath(path string) error {
	s, err := os.Stat(path)
	if err != nil {
		return err
	}
	if s.IsDir() {
		return fmt.Errorf("'%s' is a directory, not a normal file", path)
	}
	return nil
}
