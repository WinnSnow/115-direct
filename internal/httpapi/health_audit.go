package httpapi

import (
	"net/http"
)

func (s *Server) libraryHealth(w http.ResponseWriter, r *http.Request) {
	if s.Jobs == nil {
		writeError(w, 503, "jobs_unavailable", "整理服务未就绪")
		return
	}
	report, err := s.Jobs.AuditLibraryHealth(r.Context())
	if err != nil {
		writeInternal(w, err)
		return
	}
	writeJSON(w, 200, report)
}

func (s *Server) repairMissingSTRMs(w http.ResponseWriter, r *http.Request) {
	if s.Jobs == nil {
		writeError(w, 503, "jobs_unavailable", "整理服务未就绪")
		return
	}
	res, err := s.Jobs.ReconcileLibrary(r.Context())
	if err != nil {
		writeInternal(w, err)
		return
	}
	s.audit(r, "organize", "媒体库体检触发 STRM 一致性修复")
	writeJSON(w, 200, res)
}
