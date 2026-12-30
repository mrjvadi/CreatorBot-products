package attribution

import (
	"context"

	"github.com/mrjvadi/products/promo/internal/ads"
	"github.com/mrjvadi/products/promo/internal/botcopy"
	"github.com/mrjvadi/products/promo/internal/texts"
)

// endByViews ends the running ads that as many people saw as their cap says,
// and tells the owners once. Who saw one is counted on its report.
func (s *Service) endByViews(ctx context.Context) error {
	if !s.on(ctx, texts.FeatureLimits) {
		return nil
	}
	running, err := s.st.Ads(ctx, ads.Active)
	if err != nil {
		return err
	}
	for _, a := range running {
		if a.StopAfterViews == 0 {
			continue
		}
		ended, err := s.st.EndIfViewsReached(ctx, a.ID)
		if err != nil {
			return err
		}
		if !ended {
			continue
		}
		owners, err := s.st.OwnerIDs(ctx)
		if err != nil {
			return err
		}
		for _, o := range owners {
			s.tell.Notify(ctx, o, botcopy.EndedByViews(a.Title))
		}
	}
	return nil
}
