package webapi

import "net/http"

func WithRoutingErrors(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pattern := mux.Handler(r); pattern != "" {
			mux.ServeHTTP(w, r)
			return
		}

		fallback := &routingResponse{headers: make(http.Header)}
		mux.ServeHTTP(fallback, r)
		switch fallback.status {
		case http.StatusMethodNotAllowed:
			w.Header().Set("Allow", fallback.Header().Get("Allow"))
			Error(w, http.StatusMethodNotAllowed, "method_not_allowed", "Этот HTTP-метод недоступен для маршрута")
		case http.StatusBadRequest:
			Error(w, http.StatusBadRequest, "bad_request", "Некорректный HTTP-запрос")
		default:
			Error(w, http.StatusNotFound, "route_not_found", "Маршрут не найден")
		}
	})
}

type routingResponse struct {
	headers http.Header
	status  int
}

func (r *routingResponse) Header() http.Header {
	return r.headers
}

func (r *routingResponse) WriteHeader(status int) {
	r.status = status
}

func (r *routingResponse) Write(body []byte) (int, error) {
	return len(body), nil
}
