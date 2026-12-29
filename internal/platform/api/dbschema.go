package api

// DBColumn is one column of a table of the hub's DuckDB index, as the database reports it.
type DBColumn struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// DBTable is one table of the index: its columns in order and its row count.
type DBTable struct {
	Name    string     `json:"name"`
	Rows    int64      `json:"rows"`
	Columns []DBColumn `json:"columns"`
}

// DBSchema is what `agentink-cli db schema show` prints: the fingerprint of the code's DDL
// (sha256, no version number; INK-52 Q7 = A) and the tables of the live index.
type DBSchema struct {
	Fingerprint string    `json:"fingerprint"`
	Tables      []DBTable `json:"tables"`
}

// DBDriftProblem names one way the live index differs from the DDL of the code.
type DBDriftProblem struct {
	// Kind is missing_table, missing_column, extra_column or changed_type.
	Kind   string `json:"kind"`
	Table  string `json:"table"`
	Column string `json:"column,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// DBSchemaVerify is the answer of `agentink-cli db schema verify`.
type DBSchemaVerify struct {
	Fingerprint string           `json:"fingerprint"`
	Clean       bool             `json:"clean"`
	Problems    []DBDriftProblem `json:"problems,omitempty"`
}
