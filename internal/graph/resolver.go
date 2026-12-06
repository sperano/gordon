package graph

//go:generate go tool gqlgen generate

// Resolver answers the schema's queries from a Store. Its query methods
// (schema.resolvers.go) call the readers in reads.go.
type Resolver struct {
	Store Store
}
