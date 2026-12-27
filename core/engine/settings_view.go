package engine

import "PorosCore/internal/jsonrpc"

func (d WARPDevice) view() WARPDeviceView {
	return WARPDeviceView{
		Endpoint: d.Endpoint, HasPrivateKey: d.PrivateKey != "", PeerKey: d.PeerKey,
		Addresses: d.Addresses, Reserved: d.Reserved, ServerName: d.ServerName,
		HTTP: d.HTTP, RegisteredAt: d.RegisteredAt,
	}
}

func (s Settings) view() SettingsView {
	return SettingsView{
		SettingsFields: s.SettingsFields, HasProxyPassword: s.ProxyPassword != "",
		WARPWireGuard: s.WARPWireGuard.view(), WARPMASQUE: s.WARPMASQUE.view(),
	}
}

func settingsReply(s Settings, err error) (SettingsView, error) {
	if err != nil {
		return SettingsView{}, err
	}
	return s.view(), nil
}

func (e *Engine) revealSetting(p SettingsReveal) (SettingSecret, error) {
	s, err := e.Settings()
	if err != nil {
		return SettingSecret{}, err
	}
	switch p.Field {
	case SecretProxyPassword:
		return SettingSecret{Value: s.ProxyPassword}, nil
	case SecretWireGuard:
		return SettingSecret{Value: s.WARPWireGuard.PrivateKey}, nil
	case SecretMASQUE:
		return SettingSecret{Value: s.WARPMASQUE.PrivateKey}, nil
	default:
		return SettingSecret{}, jsonrpc.Failed(ReasonInvalidValue, "unknown credential")
	}
}
