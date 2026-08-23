package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/JpEbuka/opay/internal/events"
	"github.com/JpEbuka/opay/internal/model"
)

func orderCompletedPayload(t *testing.T, orderID, restaurantID, userID string, totalAmountCents int64) []byte {
	t.Helper()
	data, err := json.Marshal(events.OrderCompletedEvent{
		OrderID: orderID, RestaurantID: restaurantID, UserID: userID, TotalAmountCents: totalAmountCents,
	})
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	return data
}

func TestOrderEarningService_Handle_CreditsRestaurant(t *testing.T) {
	earnings := &fakeEarningCrediter{}
	svc := &OrderEarningService{earnings: earnings}

	err := svc.Handle(context.Background(), orderCompletedPayload(t, "order-1", "restaurant-1", "user-1", 200000))
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}

	if len(earnings.calls) != 1 {
		t.Fatalf("earning credit calls = %d, want 1", len(earnings.calls))
	}
	call := earnings.calls[0]
	if call.ownerType != model.OwnerTypeRestaurant || call.earnerUserID != "restaurant-1" {
		t.Errorf("credited %s/%s, want RESTAURANT/restaurant-1", call.ownerType, call.earnerUserID)
	}
	if call.serviceType != "order_earning" || call.reference != "order-1" {
		t.Errorf("credited service_type/reference = %s/%s, want order_earning/order-1", call.serviceType, call.reference)
	}
	if call.grossAmountCents != 200000 {
		t.Errorf("credited gross amount = %d, want 200000", call.grossAmountCents)
	}
}

func TestOrderEarningService_Handle_MissingRestaurantIDIsAnError(t *testing.T) {
	svc := &OrderEarningService{earnings: &fakeEarningCrediter{}}

	err := svc.Handle(context.Background(), orderCompletedPayload(t, "order-1", "", "user-1", 200000))
	if err == nil {
		t.Fatal("Handle() error = nil, want an error for a missing restaurant_id")
	}
}

func TestOrderEarningService_Handle_MissingOrderIDIsAnError(t *testing.T) {
	svc := &OrderEarningService{earnings: &fakeEarningCrediter{}}

	err := svc.Handle(context.Background(), orderCompletedPayload(t, "", "restaurant-1", "user-1", 200000))
	if err == nil {
		t.Fatal("Handle() error = nil, want an error for a missing order_id")
	}
}

func TestOrderEarningService_Handle_BadPayload(t *testing.T) {
	svc := &OrderEarningService{earnings: &fakeEarningCrediter{}}

	err := svc.Handle(context.Background(), []byte("not json"))
	if err == nil {
		t.Fatal("Handle() error = nil, want an error for an unparseable payload")
	}
}
