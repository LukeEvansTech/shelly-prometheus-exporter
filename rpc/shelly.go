package rpc

type DeviceConfig struct {
	Host      string
	Username  string
	Password  string
	Type      string
	Mac       string // the first MAC the host reported, see DeviceManager.pinMac
	Profile   string
	SwitchIDs []int
	CoverIDs  []int
}
