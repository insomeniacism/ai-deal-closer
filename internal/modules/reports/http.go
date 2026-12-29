package reports

import (
	"net/http"

	"ai-deal-closer/internal/platform/httpapi"
)

func (h Reports) Routes() []httpapi.Route {
	return []httpapi.Route{
		{Method: "GET", Path: "/api/state", Access: httpapi.Owner,
			Handler: httpapi.Handle(func(r *http.Request) (any, error) { return h.State(r.Context()) })},
		{Method: "GET", Path: "/api/sales", Access: httpapi.Owner, Handler: httpapi.Handle(h.sales)},
		{Method: "GET", Path: "/api/events", Access: httpapi.Owner, Handler: h.Events.Serve("trace")},
	}
}
