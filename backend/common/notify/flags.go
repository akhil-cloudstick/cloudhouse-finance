package notify

import "context"

// Once runs fn the first time a key is seen (across restarts and servers); later calls do nothing.
func (s *Service) Once(ctx context.Context, key string, fn func(ctx context.Context) error) error {
	res := s.db.WithContext(ctx).Exec(`INSERT INTO notify_flags (key) VALUES (?) ON CONFLICT (key) DO NOTHING`, key)
	if res.Error != nil || res.RowsAffected == 0 {
		return res.Error
	}
	if err := fn(ctx); err != nil {
		s.db.WithContext(ctx).Exec(`DELETE FROM notify_flags WHERE key = ?`, key)
		return err
	}
	return nil
}
