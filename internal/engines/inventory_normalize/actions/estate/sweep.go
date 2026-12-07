// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package estate

import (
	"encoding/json"
	"fmt"
	"strings"

	inventory "github.com/aurelion-solutions/backplane/internal/inventory/estate"
)

// The operation whose report is the devices a sweep of a range found.
const sweep = "sweep"

// foundDevice is one device a sweep found, as the connector says it
// (aurelion-connectors/PROTOCOL.md, `found`).
type foundDevice struct {
	Protocol   string   `json:"protocol"`
	ID         string   `json:"id"`
	Enterprise int      `json:"enterprise"`
	Maker      string   `json:"maker"`
	Addresses  []string `json:"addresses"`
}

// sweepReport turns a sweep's report into an estate report: each device
// found a network device known by what it answered with — for snmpv3
// its engine id — so a device found again, from any address, is the
// same object. A sweep sees a range, not all there is: the report is
// not complete, and finding nothing forgets nothing.
func sweepReport(connector string, raw []byte) (*inventory.Report, error) {
	var body struct {
		Found []foundDevice `json:"found"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, fmt.Errorf("%w: a sweep's report: %v", inventory.ErrBadReport, err)
	}
	report := &inventory.Report{Source: inventory.SweepSource(connector)}
	for _, d := range body.Found {
		if d.Protocol == "" || d.ID == "" || len(d.Addresses) == 0 {
			return nil, fmt.Errorf("%w: a device found with no protocol, id or address", inventory.ErrBadReport)
		}
		name := d.Addresses[0]
		if maker := strings.TrimSpace(d.Maker); maker != "" {
			name = maker + " " + name
		}
		attrs := map[string]any{"addresses": d.Addresses, "protocol": d.Protocol, "enterprise": d.Enterprise}
		if d.Maker != "" {
			attrs["maker"] = d.Maker
		}
		report.Objects = append(report.Objects, inventory.ObjectReport{
			ID: d.Protocol + ":" + d.ID, Kind: "netdevice", Name: name, Attrs: attrs,
		})
	}
	return report, nil
}
