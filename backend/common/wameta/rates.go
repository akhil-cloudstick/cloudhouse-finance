package wameta

import (
	"context"
	"time"
)

// Rates is the product's price list (cached for a minute).
func (s *Service) Rates(ctx context.Context) Rates {
	s.ratesMu.Lock()
	defer s.ratesMu.Unlock()
	if s.rates != nil && time.Since(s.ratesAt) < time.Minute {
		return *s.rates
	}
	var r Rates
	s.db.WithContext(ctx).Where("id = 1").Limit(1).Find(&r)
	s.rates, s.ratesAt = &r, time.Now()
	return r
}

// SaveRates stores the price list.
func (s *Service) SaveRates(ctx context.Context, r Rates) (Rates, error) {
	r.ID, r.UpdatedAt = 1, time.Now()
	if err := s.db.WithContext(ctx).Save(&r).Error; err != nil {
		return r, err
	}
	s.ratesMu.Lock()
	s.rates = nil
	s.ratesMu.Unlock()
	return r, nil
}

// Settings is one business's WhatsApp settings (the defaults when super admin never saved any).
func (s *Service) Settings(ctx context.Context, businessID uint) BusinessSettings {
	st := BusinessSettings{BusinessID: businessID, FreePerMonth: -1}
	s.db.WithContext(ctx).Where("business_id = ?", businessID).Limit(1).Find(&st)
	if st.FreePerMonth < 0 {
		st.FreePerMonth, st.FreeDefault = s.Rates(ctx).DefaultFree, true
	}
	return st
}

// SaveSettings stores one business's settings.
func (s *Service) SaveSettings(ctx context.Context, st BusinessSettings) (BusinessSettings, error) {
	st.UpdatedAt = time.Now()
	row := st
	if row.FreeDefault || row.FreePerMonth < 0 {
		row.FreePerMonth = -1
	}
	if err := s.db.WithContext(ctx).Save(&row).Error; err != nil {
		return st, err
	}
	return s.Settings(ctx, st.BusinessID), nil
}

// SendVia is how a business's messages go: "meta" or "qr"; "" lets the product decide (auto).
func (s *Service) SendVia(ctx context.Context, businessID uint) string {
	var v string
	s.db.WithContext(ctx).Model(&BusinessSettings{}).Where("business_id = ?", businessID).Select("send_via").Limit(1).Scan(&v)
	return v
}
