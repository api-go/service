package service

// ParseBindingsForTest checks fixed-port declarations without claiming
// well-known ports that another service may already be serving.
func ParseBindingsForTest(value string) ([]TransportBinding, error) {
	configs, err := parseListenConfigs(value)
	if err != nil {
		return nil, err
	}
	out := make([]TransportBinding, len(configs))
	for i, c := range configs {
		out[i] = TransportBinding{c.protocol, c.addr}
	}
	return out, nil
}

func (ws *WebServer) ReconcileForTest(spec string) error {
	ws.lifecycleMu.Lock()
	defer ws.lifecycleMu.Unlock()
	cfg, err := parseListenConfigs(spec)
	if err != nil {
		return err
	}
	return ws.reconcileListeners(cfg)
}
