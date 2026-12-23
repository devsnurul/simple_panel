package httpapi

import (
	"net/http"
	"time"

	"github.com/devsnurul/simple_panel/internal/agentproto"
	"github.com/devsnurul/simple_panel/internal/servers"
	"github.com/devsnurul/simple_panel/internal/tasks"
)

func (s *Server) listServers(_ http.ResponseWriter, r request) (any, error) {
	return paginate(r, func(v servers.Server) int64 { return v.ID }, s.Fleet.List)
}

func (s *Server) createServer(w http.ResponseWriter, r request) (any, error) {
	var in struct {
		Name string `json:"name"`
	}
	if err := decode(w, r, &in); err != nil {
		return nil, err
	}
	enrollment, err := s.Fleet.Create(r.Context(), r.actor, in.Name)
	return created{enrollment}, err
}

func (s *Server) getServer(_ http.ResponseWriter, r request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	return s.Fleet.Get(r.Context(), id)
}

func (s *Server) deleteServer(_ http.ResponseWriter, r request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	return nil, s.Fleet.Delete(r.Context(), r.actor, id, r.URL.Query().Get("confirm"))
}

func (s *Server) issueEnrollment(_ http.ResponseWriter, r request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	enrollment, err := s.Fleet.IssueToken(r.Context(), r.actor, id)
	return created{enrollment}, err
}

func (s *Server) serverMetrics(_ http.ResponseWriter, r request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	period, ok := map[string]time.Duration{"": time.Hour, "1h": time.Hour, "24h": 24 * time.Hour, "7d": servers.MetricsRetention}[r.URL.Query().Get("period")]
	if !ok {
		return nil, badRequest("The period must be 1h, 24h or 7d.")
	}
	return s.Fleet.History(r.Context(), id, period)
}

func (s *Server) serverServices(_ http.ResponseWriter, r request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	return servers.Call(r.Context(), s.Fleet, id, agentproto.ListServices, agentproto.Empty{})
}

func (s *Server) rotateCredentials(_ http.ResponseWriter, r request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	if _, err := s.Fleet.Get(r.Context(), id); err != nil {
		return nil, err
	}
	task, err := s.Tasks.Enqueue(r.Context(), tasks.Request{Kind: agentproto.RotateCredentials.Name, ServerID: &id, CreatedBy: &r.actor.ID, IP: r.ip})
	return created{task}, err
}

func (s *Server) enrollAgent(w http.ResponseWriter, r request) (any, error) {
	if !s.limits.allow("enroll:"+network(r.ip), 30, 15*time.Minute) {
		return nil, errRateLimited
	}
	var in agentproto.EnrollRequest
	if err := decode(w, r, &in); err != nil {
		return nil, err
	}
	id, err := s.Fleet.Enroll(r.Context(), in, r.ip)
	return agentproto.EnrollResponse{ServerID: id}, err
}
