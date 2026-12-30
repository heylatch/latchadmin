package web

import (
	"net/http"

	"github.com/heylatch/latchadmin/internal/perms"
	"github.com/heylatch/latchadmin/internal/players"
	"github.com/heylatch/latchadmin/internal/store"
)

// ---------- Reports, notes, the queue and presets ----------

func (s *Server) moderationRoutes() {
	m := s.mux
	m.HandleFunc("GET /api/servers/{id}/reports", s.api("players.reports", s.reports))
	m.HandleFunc("POST /api/servers/{id}/reports/{rid}/claim", s.api("players.reports", s.reportClaim))
	m.HandleFunc("POST /api/servers/{id}/reports/{rid}/close", s.api("players.reports", s.reportClose))
	m.HandleFunc("POST /api/servers/{id}/reports/{rid}/reopen", s.api("players.reports", s.reportReopen))
	m.HandleFunc("POST /api/servers/{id}/players/{account}/notes", s.api("players.kick", s.noteAdd))
	m.HandleFunc("DELETE /api/servers/{id}/players/{account}/notes/{note}", s.api(signedIn, s.noteRemove)) // your own or anyone's: checked by the app
	m.HandleFunc("GET /api/servers/{id}/queue", s.api("players.whitelist", s.queue))
	m.HandleFunc("POST /api/servers/{id}/queue/priority", s.api("players.whitelist", s.priorityAdd))
	m.HandleFunc("DELETE /api/servers/{id}/queue/priority/{account}", s.api("players.whitelist", s.priorityRemove))
	m.HandleFunc("GET /api/presets", s.api(signedIn, s.presets)) // permission checked in the handler (any of three)
	m.HandleFunc("PUT /api/presets", s.api("panel.settings", s.savePresets))
}

func (s *Server) reports(w http.ResponseWriter, r *http.Request, _ ctxUser) error {
	sv, err := s.server(r)
	if err != nil {
		return err
	}
	list, err := s.App.Reports(sv.ID, r.URL.Query().Get("status"))
	if err != nil {
		return playerErr(err)
	}
	writeJSON(w, 200, list)
	return nil
}

// reportAnswer sends a report as it is after a change.
func reportAnswer(w http.ResponseWriter, r players.Report, err error) error {
	if err != nil {
		return playerErr(err)
	}
	writeJSON(w, 200, r)
	return nil
}

func (s *Server) reportClaim(w http.ResponseWriter, r *http.Request, u ctxUser) error {
	sv, err := s.server(r)
	if err != nil {
		return err
	}
	rep, err := s.App.ClaimReport(sv.ID, panelActor(u), r.PathValue("rid"))
	return reportAnswer(w, rep, err)
}

func (s *Server) reportClose(w http.ResponseWriter, r *http.Request, u ctxUser) error {
	var in struct{ Outcome string }
	if err := decode(r, &in); err != nil {
		return err
	}
	sv, err := s.server(r)
	if err != nil {
		return err
	}
	rep, err := s.App.CloseReport(sv.ID, panelActor(u), r.PathValue("rid"), in.Outcome)
	return reportAnswer(w, rep, err)
}

func (s *Server) reportReopen(w http.ResponseWriter, r *http.Request, u ctxUser) error {
	sv, err := s.server(r)
	if err != nil {
		return err
	}
	rep, err := s.App.ReopenReport(sv.ID, panelActor(u), r.PathValue("rid"))
	return reportAnswer(w, rep, err)
}

func (s *Server) noteAdd(w http.ResponseWriter, r *http.Request, u ctxUser) error {
	var in struct{ Text string }
	if err := decode(r, &in); err != nil {
		return err
	}
	sv, err := s.server(r)
	if err != nil {
		return err
	}
	acc, err := accountParam(r)
	if err != nil {
		return err
	}
	n, err := s.App.AddNote(sv.ID, panelActor(u), acc, in.Text)
	if err != nil {
		return playerErr(err)
	}
	writeJSON(w, 201, n)
	return nil
}

func (s *Server) noteRemove(w http.ResponseWriter, r *http.Request, u ctxUser) error {
	if !perms.Has(u.Permissions, "players.kick") && !perms.Has(u.Permissions, "players.ban") {
		return errForbidden
	}
	sv, err := s.server(r)
	if err != nil {
		return err
	}
	acc, err := accountParam(r)
	if err != nil {
		return err
	}
	if _, err := s.App.RemoveNote(sv.ID, panelActor(u), u.Permissions, acc, r.PathValue("note")); err != nil {
		return playerErr(err)
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
	return nil
}

func (s *Server) queue(w http.ResponseWriter, r *http.Request, _ ctxUser) error {
	sv, err := s.server(r)
	if err != nil {
		return err
	}
	v, err := s.App.QueueOf(sv)
	if err != nil {
		return fail(500, "playersDamaged", sentence(err.Error()))
	}
	writeJSON(w, 200, v)
	return nil
}

func (s *Server) priorityAdd(w http.ResponseWriter, r *http.Request, u ctxUser) error {
	var in struct{ AccountID, Name, Note string }
	if err := decode(r, &in); err != nil {
		return err
	}
	sv, err := s.server(r)
	if err != nil {
		return err
	}
	if err := s.App.AddPriority(sv.ID, panelActor(u), in.AccountID, in.Name, in.Note); err != nil {
		return playerErr(err)
	}
	return s.queue(w, r, u)
}

func (s *Server) priorityRemove(w http.ResponseWriter, r *http.Request, u ctxUser) error {
	sv, err := s.server(r)
	if err != nil {
		return err
	}
	acc, err := accountParam(r)
	if err != nil {
		return err
	}
	if err := s.App.RemovePriority(sv.ID, panelActor(u), acc); err != nil {
		return playerErr(err)
	}
	return s.queue(w, r, u)
}

// presets lists the ready-made reasons, for whoever uses them (kicks, warnings, bans) or edits them.
func (s *Server) presets(w http.ResponseWriter, r *http.Request, u ctxUser) error {
	if !perms.Has(u.Permissions, "players.kick") && !perms.Has(u.Permissions, "players.ban") && !perms.Has(u.Permissions, "panel.settings") {
		return errForbidden
	}
	writeJSON(w, 200, s.App.Presets())
	return nil
}

func (s *Server) savePresets(w http.ResponseWriter, r *http.Request, u ctxUser) error {
	var in []store.Preset
	if err := decode(r, &in); err != nil {
		return err
	}
	list, err := s.App.SavePresets(u.Username, in)
	if err != nil {
		return playerErr(err)
	}
	writeJSON(w, 200, list)
	return nil
}
