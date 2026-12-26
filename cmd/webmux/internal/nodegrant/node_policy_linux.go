//go:build linux

package nodegrant

import "github.com/rainchan/webmux/internal/fleetbootstrap"

// ReloadNodeFile is the opt-in read-only node-group projection. Default
// ReloadFile continues to enforce root-only 0600. Any read/parse failure
// invalidates the previous grants, as for the stock inventory reader.
func (i *Inventory) ReloadNodeFile(path string, gatewayGID uint32) error {
	i.reload.Lock()
	defer i.reload.Unlock()
	data, err := fleetbootstrap.ReadNodePolicyFile(path, gatewayGID, maxBytes)
	if err != nil {
		i.replace(nil)
		return errInvalid
	}
	return i.replaceJSON(data)
}
