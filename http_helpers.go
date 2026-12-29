package main

import (
	"log"
	"net/http"
	"net/url"
)

func (a *App) requireUser(w http.ResponseWriter, r *http.Request) (User, bool) {
	user, ok := a.sessionUser(r)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return User{}, false
	}
	return user, true
}

func (a *App) sessionUser(r *http.Request) (User, bool) {
	cookie, err := r.Cookie("laundry_session")
	if err != nil {
		return User{}, false
	}
	user, ok := a.sessions.get(cookie.Value)
	if !ok {
		return User{}, false
	}
	return user, true
}

func (a *App) requireRoles(w http.ResponseWriter, r *http.Request, allowed ...string) (User, bool) {
	user, ok := a.requireUser(w, r)
	if !ok {
		return User{}, false
	}
	for _, role := range allowed {
		if user.Role == role {
			return user, true
		}
	}
	http.Error(w, "Anda tidak memiliki izin untuk melakukan tindakan ini.", http.StatusForbidden)
	return User{}, false
}

func (a *App) startSession(w http.ResponseWriter, r *http.Request, user User) {
	token, err := a.sessions.create(user)
	if err != nil {
		a.serverError(w, "membuat sesi", err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "laundry_session",
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (a *App) render(w http.ResponseWriter, data PageData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := a.templates.ExecuteTemplate(w, "page.html", data); err != nil {
		log.Printf("merender halaman: %v", err)
		http.Error(w, "Halaman tidak dapat ditampilkan.", http.StatusInternalServerError)
	}
}

func (a *App) renderError(w http.ResponseWriter, page, message string) {
	a.render(w, PageData{Page: page, Title: "Laundry Kiloan", Error: message})
}

func (a *App) serverError(w http.ResponseWriter, operation string, err error) {
	log.Printf("%s: %v", operation, err)
	http.Error(w, "Terjadi kesalahan saat memproses data. Periksa terminal VS Code.", http.StatusInternalServerError)
}

func (a *App) redirectNotice(w http.ResponseWriter, r *http.Request, notice string) {
	http.Redirect(w, r, "/?notice="+url.QueryEscape(notice), http.StatusSeeOther)
}
