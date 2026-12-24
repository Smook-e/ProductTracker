package httpapi

import (
	"encoding/json"
	"reflect"

	"github.com/danielgtaylor/huma/v2"
)

// Optional tells an omitted JSON field apart from one set to null, so that an
// update can leave a value alone or clear it.
type Optional[T any] struct {
	Set   bool
	Value *T
}

// UnmarshalJSON is only called for fields present in the document.
func (o *Optional[T]) UnmarshalJSON(b []byte) error {
	o.Set = true
	return json.Unmarshal(b, &o.Value)
}

// Schema describes the field as a nullable T.
func (o Optional[T]) Schema(r huma.Registry) *huma.Schema {
	s := huma.SchemaFromType(r, reflect.TypeFor[T]())
	s.Nullable = true
	return s
}
