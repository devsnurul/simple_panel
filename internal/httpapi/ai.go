package httpapi

import (
	"context"
	"net/http"

	"github.com/devsnurul/simple_panel/internal/mcpgateway"
)

func (s *Server) aiOverview(_ http.ResponseWriter, r request) (any, error) {
	return s.AI.Overview(r.Context())
}

type switchInput struct {
	Enabled *bool `json:"enabled"`
}

func decodeSwitch(w http.ResponseWriter, r request) (bool, error) {
	var in switchInput
	if err := decode(w, r, &in); err != nil {
		return false, err
	}
	if in.Enabled == nil {
		return false, badRequest("Say whether to enable or disable.")
	}
	return *in.Enabled, nil
}

func (s *Server) aiSettings(w http.ResponseWriter, r request) (any, error) {
	on, err := decodeSwitch(w, r)
	if err != nil {
		return nil, err
	}
	return nil, s.AI.SetEnabled(r.Context(), r.actor, on)
}

func (s *Server) aiTool(w http.ResponseWriter, r request) (any, error) {
	on, err := decodeSwitch(w, r)
	if err != nil {
		return nil, err
	}
	return nil, s.AI.SetToolEnabled(r.Context(), r.actor, r.PathValue("name"), on)
}

func (s *Server) aiClients(_ http.ResponseWriter, r request) (any, error) {
	return paginate(r, func(c mcpgateway.Connection) int64 { return c.ID }, func(ctx context.Context, before int64, limit int) ([]mcpgateway.Connection, error) {
		return s.AI.Connections(ctx, r.actor, before, limit)
	})
}

func (s *Server) aiDisconnect(_ http.ResponseWriter, r request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	return nil, s.AI.Disconnect(r.Context(), r.actor, id)
}

func (s *Server) aiActivity(_ http.ResponseWriter, r request) (any, error) {
	q := r.URL.Query()
	filter := mcpgateway.Filter{Search: q.Get("search"), Status: q.Get("status")}
	return paginate(r, func(a mcpgateway.Activity) int64 { return a.ID }, func(ctx context.Context, before int64, limit int) ([]mcpgateway.Activity, error) {
		return s.AI.Activity(ctx, r.actor, filter, before, limit)
	})
}

func (s *Server) aiDescribe(w http.ResponseWriter, r request) (any, error) {
	var in mcpgateway.AuthorizationRequest
	if err := decode(w, r, &in); err != nil {
		return nil, err
	}
	return s.AI.Describe(r.Context(), r.actor, in)
}

func (s *Server) aiDecide(w http.ResponseWriter, r request) (any, error) {
	var in struct {
		Request   mcpgateway.AuthorizationRequest `json:"request"`
		Approve   bool                            `json:"approve"`
		ServerIDs []int64                         `json:"server_ids"`
	}
	if err := decode(w, r, &in); err != nil {
		return nil, err
	}
	url, err := s.AI.Decide(r.Context(), r.actor, in.Request, in.Approve, in.ServerIDs)
	return map[string]string{"redirect_url": url}, err
}
