package source

import "context"

type scopesKey struct{}

func WithScopes(ctx context.Context, scopes []ReadScope) context.Context {
	return context.WithValue(ctx, scopesKey{}, append([]ReadScope(nil), scopes...))
}
func Scopes(ctx context.Context) []ReadScope {
	scopes, _ := ctx.Value(scopesKey{}).([]ReadScope)
	return append([]ReadScope(nil), scopes...)
}
func IsScoped(ctx context.Context) bool { _, ok := ctx.Value(scopesKey{}).([]ReadScope); return ok }
