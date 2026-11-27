package api

import (
	"fmt"
	"net/http"
	"time"

	"github.com/nagayon-935/conduit/internal/control"
)

func (h *Handler) policy() control.Policy {
	p := control.DefaultPolicy()
	p.GraceMinutes = int(h.config.GracePeriod / time.Minute)
	p.SSHIdleMinutes = int(h.config.IdleTimeout / time.Minute)
	p.Recording = h.config.RecordingEnabled
	if p.GraceMinutes == 0 {
		p.GraceMinutes = 5
	}
	_ = h.control.Get("settings", "policy", &p)
	return p
}

func (h *Handler) settings(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		writeJSON(w, 200, h.policy())
		return
	}
	p := h.policy()
	p.Revision = 0
	if !decodePatch(w, r, &p) {
		return
	}
	if p.Revision < 1 || p.GraceMinutes < 1 || p.GraceMinutes > 120 || p.SSHIdleMinutes < 0 || p.SSHIdleMinutes > 1440 || p.LoginHours < 1 || p.LoginHours > 24 || p.LoginIdleMinutes < 5 || p.LoginIdleMinutes > p.LoginHours*60 || p.RecordingBytes > 1024*1024*1024*1024 || p.ShareTTL < 1 || p.ShareTTL > 1440 || p.RecordingDays < 1 || p.LogDays < 1 || p.AuditDays < 1 || p.RecordingDays > 3650 || p.LogDays > 3650 || p.AuditDays > 3650 || p.RecordingBytes < 1024*1024 {
		invalid(w, fmt.Errorf("invalid retention policy"))
		return
	}
	if !h.beginChange(w, r) {
		return
	}
	defer h.access.Unlock()
	old := h.policy()
	if p.Revision != old.Revision {
		apiError(w, 409, "別の管理者が設定を更新しました。再読み込みしてください", "REVISION_CONFLICT")
		return
	}
	p.Revision++
	if e := h.control.Save(who(r).User.ID, "settings", "policy", "", p); e != nil {
		unavailable(w, e)
		return
	}
	h.cancelPendingLocked()
	for _, info := range h.sessions.List() {
		if old.Recording != p.Recording {
			h.terminateLocked(info.ID, "recording_policy_changed")
			continue
		}
		if s, e := h.sessions.Get(info.ID); e == nil {
			s.ConfigureLimits(time.Duration(p.GraceMinutes)*time.Minute, time.Duration(p.SSHIdleMinutes)*time.Minute)
		}
	}
	h.enforceLocked()
	writeJSON(w, 200, p)
}
