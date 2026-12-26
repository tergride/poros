package profile

import (
	"encoding/json"
	"errors"
	"strings"
)

// parseThroneLink reads throne://add/<base64url of the profile's JSON>, the deep link Throne shares a server with. Its
// JSON is a sing-box outbound with the profile's name as the tag, so the sing-box reader takes it. Throne's other
// links name no server.
func parseThroneLink(link string) (Profile, error) {
	servers, tag, err := throneServers(link)
	if err != nil {
		return Profile{}, err
	}
	if servers.count > 1 {
		return Profile{}, errors.New("the link holds several WireGuard peers; import it as a list")
	}
	p, err := servers.read(0)
	if p.Name == "" {
		p.Name = tag
	}
	return p, err
}

func throneServers(link string) (serverSet, string, error) {
	_, rest, _ := strings.Cut(link, "://")
	command, data, _ := strings.Cut(rest, "/")
	if !strings.EqualFold(command, "add") {
		return serverSet{}, "", ErrNotLink
	}
	raw, ok := decodeLinkBase64(data)
	if !ok || !json.Valid(raw) {
		return serverSet{}, "", errors.New("the throne://add/ link is damaged")
	}
	servers, tag := singBoxOutbound(raw)
	if servers.count == 0 {
		return serverSet{}, "", unsupported("the throne://add/ link holds no server Poros can run")
	}
	return servers, tag, nil
}
