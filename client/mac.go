package client

import (
	"fmt"
	"strings"
)

// CheckMac refuses a reply that does not carry the MAC pinned for its host.
func CheckMac(pinned, reported string) error {
	pinned, reported = strings.ToLower(pinned), strings.ToLower(reported)
	if reported != pinned {
		return fmt.Errorf("reply refused: reported MAC (%d bytes) differs from the pinned value", len(reported))
	}
	return nil
}
