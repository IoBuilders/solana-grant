package filterpersistence

func Models() []any {
	return []any{
		&TransactionFilter{},
		&SyncState{},
		&ParameterDefinition{},
		&SplNativeSpecification{},
		&AnchorSpecification{},
		&EventFilter{},
	}
}
