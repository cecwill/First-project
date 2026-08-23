package service

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/JpEbuka/opay/internal/events"
	"github.com/JpEbuka/opay/internal/model"
)

// OrderEarningService reacts to chowdeck's order.completed event by
// crediting the restaurant's earnings wallet via EarningCreditService -
// the restaurant-side counterpart to TripSettlementService's driver
// crediting.
type OrderEarningService struct {
	earnings earningCrediter
}

func NewOrderEarningService(earnings *EarningCreditService) *OrderEarningService {
	return &OrderEarningService{earnings: earnings}
}

// Handle decodes an order.completed payload and credits the restaurant.
// Returned errors are infrastructure-only (bad payload, database errors) -
// see EarningCreditService.Credit for why a credit failure there is
// logged, not surfaced as an error from this Handle.
func (s *OrderEarningService) Handle(ctx context.Context, payload []byte) error {
	var evt events.OrderCompletedEvent
	if err := json.Unmarshal(payload, &evt); err != nil {
		return fmt.Errorf("order earning: decode payload: %w", err)
	}
	if evt.RestaurantID == "" {
		return fmt.Errorf("order earning: order.completed event missing restaurant_id")
	}
	if evt.OrderID == "" {
		return fmt.Errorf("order earning: order.completed event missing order_id")
	}

	return s.earnings.Credit(ctx, model.OwnerTypeRestaurant, evt.RestaurantID, "order_earning", evt.OrderID, evt.TotalAmountCents)
}
