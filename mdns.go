package main

import (
	"log"
	"net"
	"strings"

	"kassett/dnsmessage"
)

// announce answers "who is <host>.local?" on the home network, so the phone finds
// the computer even when its address changes. Windows usually answers too; this
// is a backup, so failing here is fine.
func announce(host string) {
	group := &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}
	c, err := net.ListenMulticastUDP("udp4", nil, group)
	if err != nil {
		log.Println("mdns:", err)
		return
	}
	buf := make([]byte, 9000)
	for {
		n, from, err := c.ReadFromUDP(buf)
		if err != nil {
			log.Println("mdns:", err)
			return
		}
		var q dnsmessage.Message
		if q.Unpack(buf[:n]) != nil || q.Response {
			continue
		}
		for _, x := range q.Questions {
			if !strings.EqualFold(x.Name.String(), host+".") || (x.Type != dnsmessage.TypeA && x.Type != dnsmessage.TypeALL) {
				continue
			}
			ips := lanIPs()
			if len(ips) == 0 {
				break
			}
			var a dnsmessage.AResource
			copy(a.A[:], ips[0].To4())
			for _, ip := range ips { // prefer the address on the asker's network
				if ip.Mask(net.CIDRMask(24, 32)).Equal(from.IP.Mask(net.CIDRMask(24, 32))) {
					copy(a.A[:], ip.To4())
				}
			}
			m := dnsmessage.Message{
				Header:  dnsmessage.Header{Response: true, Authoritative: true},
				Answers: []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: x.Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 60}, Body: &a}},
			}
			to := group
			if from.Port != 5353 { // a simple one-off question
				m.ID, m.Questions, to = q.ID, []dnsmessage.Question{x}, from
			}
			if b, err := m.Pack(); err == nil {
				c.WriteToUDP(b, to)
			}
			break
		}
	}
}
