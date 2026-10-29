package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/yourtionguo/CodeAtlas/internal/source"
	"github.com/yourtionguo/CodeAtlas/pkg/models"
)

func readQueryScopes(c *gin.Context) ([]source.ReadScope, bool, error) {
	q := c.Request.URL.Query()
	if q.Has("scopes") {
		if q.Has("repo_id") || q.Has("revision") || q.Has("generation") || len(q.Get("scopes")) > 16384 {
			return nil, true, models.ErrInvalidScope
		}
		var scopes []source.ReadScope
		if err := json.Unmarshal([]byte(q.Get("scopes")), &scopes); err != nil {
			return nil, true, models.ErrInvalidScope
		}
		_, err := scopedRepoIDs(scopes, nil)
		return scopes, true, err
	}
	if !q.Has("repo_id") && !q.Has("revision") && !q.Has("generation") {
		return nil, false, nil
	}
	scopes := []source.ReadScope{queryReadScope(c, c.Query("repo_id"))}
	_, err := scopedRepoIDs(scopes, nil)
	return scopes, true, err
}

// scopeWriter buffers non-streaming JSON until the read transaction and source
// checks succeed. Failed scope validation cannot leak a partial success body.
type scopeWriter struct {
	gin.ResponseWriter
	header  http.Header
	body    bytes.Buffer
	status  int
	written bool
}

func (w *scopeWriter) Header() http.Header { return w.header }
func (w *scopeWriter) WriteHeader(code int) {
	if !w.written {
		w.status = code
	}
}
func (w *scopeWriter) WriteHeaderNow() {
	w.written = true
	if w.status == 0 {
		w.status = http.StatusOK
	}
}
func (w *scopeWriter) Write(body []byte) (int, error)       { w.WriteHeaderNow(); return w.body.Write(body) }
func (w *scopeWriter) WriteString(body string) (int, error) { return w.Write([]byte(body)) }
func (w *scopeWriter) Status() int {
	if w.status == 0 {
		return http.StatusOK
	}
	return w.status
}
func (w *scopeWriter) Size() int {
	if !w.written {
		return -1
	}
	return w.body.Len()
}
func (w *scopeWriter) Written() bool { return w.written }
func (w *scopeWriter) Flush()        { w.WriteHeaderNow() }

// OptionalScope applies the shared snapshot to relationship and chunk reads.
// Their domain handlers remain the same for unscoped compatibility requests.
func OptionalScope(db *models.DB, action gin.HandlerFunc, symbolSubject bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		scopes, requested, err := readQueryScopes(c)
		if !requested {
			action(c)
			return
		}
		if err != nil || db == nil {
			scopedReadError(c, models.ErrInvalidScope)
			return
		}
		writer := &scopeWriter{ResponseWriter: c.Writer, header: c.Writer.Header().Clone()}
		var payload interface{}
		err = db.WithReadScopes(c.Request.Context(), scopes, func(ctx context.Context, _ map[string]*models.IndexPublication) error {
			var subject string
			if symbolSubject {
				id, err := uuid.Parse(c.Param("id"))
				if err != nil {
					return models.ErrInvalidScope
				}
				subject = id.String()
				if _, err := models.ResolveScopedSourceRefs(ctx, []string{subject}); err != nil {
					return err
				}
			}
			originalWriter, originalRequest := c.Writer, c.Request
			c.Writer = writer
			c.Request = c.Request.WithContext(ctx)
			func() { defer func() { c.Writer = originalWriter; c.Request = originalRequest }(); action(c) }()
			if writer.Status() >= 400 {
				return nil
			}
			decoder := json.NewDecoder(bytes.NewReader(writer.body.Bytes()))
			decoder.UseNumber()
			if err := decoder.Decode(&payload); err != nil {
				return err
			}
			ids := []string{}
			if subject != "" {
				ids = append(ids, subject)
			}
			walkSymbols(payload, func(object map[string]interface{}, id string) { ids = append(ids, id) })
			refs, err := models.ResolveScopedSourceRefs(ctx, ids)
			if err != nil {
				return err
			}
			walkSymbols(payload, func(object map[string]interface{}, id string) { object["source_ref"] = refs[id] })
			if root, ok := payload.(map[string]interface{}); ok {
				root["scopes"] = source.Scopes(ctx)
				if subject != "" {
					root["subject_source_ref"] = refs[subject]
				}
			}
			return nil
		})
		if err != nil {
			scopedReadError(c, err)
			return
		}
		for key, values := range writer.header {
			c.Writer.Header()[key] = values
		}
		if writer.Status() >= 400 {
			c.Data(writer.Status(), "application/json", writer.body.Bytes())
			return
		}
		c.JSON(http.StatusOK, payload)
	}
}

func walkSymbols(value interface{}, visit func(map[string]interface{}, string)) {
	switch node := value.(type) {
	case map[string]interface{}:
		if id, ok := node["symbol_id"].(string); ok && id != "" {
			visit(node, id)
		}
		for key, child := range node {
			if key != "source_ref" && key != "subject_source_ref" {
				walkSymbols(child, visit)
			}
		}
	case []interface{}:
		for _, child := range node {
			walkSymbols(child, visit)
		}
	}
}
