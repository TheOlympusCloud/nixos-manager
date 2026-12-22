package server

import "net/http"

// selfUpdateRoutes add the update of nixos-manager itself. Starting one
// switches the host to a new system, so no API token reaches it: the web login only.
func (s *Server) selfUpdateRoutes(api *http.ServeMux) {
	if s.SelfUpdate == nil {
		return
	}
	api.HandleFunc("GET /api/self-update", get(func(r *http.Request) (any, error) {
		return s.SelfUpdate.Status(r.Context(), r.URL.Query().Get("refresh") == "true"), nil
	}))
	api.HandleFunc("POST /api/self-update", post(func(r *http.Request, _ struct{}) (any, error) {
		if err := s.SelfUpdate.Start(r.Context()); err != nil {
			return nil, err
		}
		return s.SelfUpdate.Status(r.Context(), false), nil
	}))
}
