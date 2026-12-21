package store

import "context"

// File is an archived, pending or failed download.
type File struct {
	ID          int64  `json:"-"`
	PostID      int64  `json:"-"`
	URL         string `json:"url"`
	Kind        string `json:"kind"`
	AttachID    int64  `json:"attach_id,omitempty"`
	Name        string `json:"name,omitempty"`
	Path        string `json:"path,omitempty"` // relative to the data directory, with forward slashes
	SHA256      string `json:"sha256,omitempty"`
	Size        int64  `json:"size,omitempty"`
	ContentType string `json:"content_type,omitempty"`
	Status      string `json:"status"`
	Error       string `json:"error,omitempty"`
}

// Download statuses.
const (
	StatusPending = "pending"
	StatusOK      = "ok"
	StatusFailed  = "failed"
)

// TopicFiles lists the files of a topic in post order. A file used by several
// posts appears once for each.
func (s *Store) TopicFiles(ctx context.Context, topicID int64) ([]File, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT f.id, p.id, f.url, f.kind, f.attach_id, f.name, f.local_path, f.sha256, f.size,
			f.content_type, f.status, f.error
		FROM posts p
		JOIN post_files pf ON pf.post_id = p.id
		JOIN files f ON f.id = pf.file_id
		WHERE p.topic_id = ?
		ORDER BY p.posted_at, p.id, pf.position`, topicID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var files []File
	for rows.Next() {
		var f File
		err := rows.Scan(&f.ID, &f.PostID, &f.URL, &f.Kind, &f.AttachID, &f.Name, &f.Path, &f.SHA256, &f.Size,
			&f.ContentType, &f.Status, &f.Error)
		if err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	return files, rows.Err()
}

// SaveDownload records the result of trying to download a file.
func (s *Store) SaveDownload(ctx context.Context, f File) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE files SET name = ?, local_path = ?, sha256 = ?, size = ?, content_type = ?,
			status = ?, error = ?, fetched_at = ?
		WHERE id = ?`,
		f.Name, f.Path, f.SHA256, f.Size, f.ContentType, f.Status, f.Error, now(), f.ID)
	return err
}
