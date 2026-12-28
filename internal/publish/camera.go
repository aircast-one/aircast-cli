package publish

import "net/netip"

type Camera struct {
	ID     string `json:"id" example:"siyi"`
	Label  string `json:"label" example:"SIYI camera"`
	Models string `json:"models" example:"A8 mini, ZR10, ZT30"`
	Note   string `json:"note,omitempty"`
	Photo  string `json:"photo,omitempty"`
	CIDR   string `json:"cidr" example:"192.168.144.2/24"`
	Host   string `json:"host" example:"192.168.144.25"`
	Name   string `json:"name" example:"siyi"`
}

func (c Camera) valid() bool {
	host, err := netip.ParseAddr(c.Host)
	if err != nil || !cameraPattern.MatchString(c.ID) || !cameraPattern.MatchString(c.Name) || c.Label == "" {
		return false
	}
	port, err := netip.ParsePrefix(c.CIDR)
	return err == nil && host.Is4() && host.IsPrivate() && port.Bits() >= 16 && port.Contains(host) && port.Addr() != host
}
