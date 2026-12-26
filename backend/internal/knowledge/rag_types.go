package knowledge

type RAGScope struct {
	Kind       string   `json:"kind"`
	DocumentID string   `json:"documentId,omitempty"`
	BookID     string   `json:"bookId,omitempty"`
	FolderID   string   `json:"folderId,omitempty"`
	BookIDs    []string `json:"bookIds,omitempty"`
	TagIDs     []string `json:"tagIds,omitempty"`
}

type RAGSource struct {
	ChunkID    string `json:"chunkId"`
	DocumentID string `json:"documentId"`
	BookID     string `json:"bookId"`
	BookName   string `json:"bookName"`
	Title      string `json:"title"`
	Section    string `json:"section"`
	Text       string `json:"text"`
	Revision   int64  `json:"revision"`
	UpdatedAt  int64  `json:"updatedAt"`
	Ordinal    int    `json:"ordinal"`
	Stale      bool   `json:"stale,omitempty"`
}

type RAGTurn struct {
	Warning          string      `json:"warning,omitempty"`
	Question         string      `json:"question"`
	Answer           string      `json:"answer"`
	Model            string      `json:"model"`
	ModelID          string      `json:"modelId,omitempty"`
	SettingsRevision int64       `json:"settingsRevision,omitempty"`
	Mode             string      `json:"mode"`
	Scope            RAGScope    `json:"scope"`
	Sources          []RAGSource `json:"sources"`
	CreatedAt        int64       `json:"createdAt"`
}
