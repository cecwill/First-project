// Package events connects opay to the platform's shared NATS broker: it
// subscribes to trip-service's trip.completed and authentication's
// user.registered, and publishes payment.completed/payment.failed so
// trip-service (cancel-on-failure) and notification-service (rider
// notification) can react without opay calling them directly.
package events

import (
	"encoding/json"
	"fmt"

	"github.com/nats-io/nats.go"
)

const (
	// SubjectTripCompleted is published by trip-service (uber) when a trip
	// finishes - opay subscribes to know a fare is ready to charge.
	SubjectTripCompleted = "trip.completed"

	// SubjectPaymentCompleted/SubjectPaymentFailed are published by opay.
	// trip-service subscribes to SubjectPaymentFailed to cancel a trip
	// whose payment couldn't be captured (its PaymentFailedEvent contract
	// is {trip_id, reason} - the user_id field here is an addition JSON
	// decoding on that side simply ignores). notification-service
	// subscribes to both to notify the rider.
	SubjectPaymentCompleted = "payment.completed"
	SubjectPaymentFailed    = "payment.failed"

	// SubjectUserRegistered is published by authentication right after a
	// signup commits. opay subscribes to provision the new user's shadow
	// row, CUSTOMER wallet, and virtual deposit accounts - authentication's
	// user_id is the only identity opay accepts from this point on (see
	// UserService.ProvisionCustomer's own doc comment); opay no longer
	// mints user_id itself.
	SubjectUserRegistered = "user.registered"

	// SubjectOrderCompleted is published by chowdeck when an order is
	// marked DELIVERED - opay subscribes to credit the restaurant's
	// earnings wallet (see EarningCreditService).
	SubjectOrderCompleted = "order.completed"

	// SubjectDriverEarningCredited/SubjectRestaurantEarningCredited are
	// published by opay once EarningCreditService successfully credits a
	// driver's or restaurant's earnings wallet - for Grafana metrics/
	// admin-service to consume later, no subscriber yet.
	SubjectDriverEarningCredited     = "driver.earning.credited"
	SubjectRestaurantEarningCredited = "restaurant.earning.credited"
)

// TripCompletedEvent is the subset of trip-service's Trip payload opay
// actually needs - decoded into this local struct rather than importing
// uber's Go types, same cross-repo JSON-contract-only boundary every
// service in this platform already follows.
type TripCompletedEvent struct {
	ID        string `json:"id"`
	RiderID   string `json:"rider_id"`
	DriverID  string `json:"driver_id"`
	FareCents int64  `json:"fare_cents"`
}

// OrderCompletedEvent mirrors chowdeck's order.completed payload.
// RestaurantID is authentication service's restaurants.id (a UUID), not
// chowdeck's own Mongo ObjectID for the restaurant - see this platform's
// Phase 0 identity-reconciliation note (chowdeck's Restaurant now carries
// authentication_restaurant_id for exactly this reason).
type OrderCompletedEvent struct {
	OrderID          string `json:"order_id"`
	RestaurantID     string `json:"restaurant_id"`
	UserID           string `json:"user_id"`
	TotalAmountCents int64  `json:"total_amount_cents"`
}

// EarningCreditedEvent is what opay publishes on
// SubjectDriverEarningCredited/SubjectRestaurantEarningCredited.
type EarningCreditedEvent struct {
	UserID           string `json:"user_id"`
	OwnerType        string `json:"owner_type"`
	ServiceType      string `json:"service_type"`
	ServiceReference string `json:"service_reference"`
	NetAmountCents   int64  `json:"net_amount_cents"`
}

// PaymentCompletedEvent/PaymentFailedEvent are what opay publishes.
type PaymentCompletedEvent struct {
	TripID    string `json:"trip_id"`
	UserID    string `json:"user_id"`
	FareCents int64  `json:"fare_cents"`
}

type PaymentFailedEvent struct {
	TripID string `json:"trip_id"`
	UserID string `json:"user_id"`
	Reason string `json:"reason"`
}

// UserRegisteredEvent mirrors authentication's user.registered payload -
// decoded into this local struct rather than importing authentication's Go
// types, same cross-repo JSON-contract-only boundary every service in this
// platform already follows.
type UserRegisteredEvent struct {
	UserID    string `json:"user_id"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Email     string `json:"email"`
	Phone     string `json:"phone_number"`
}

type Publisher struct {
	nc *nats.Conn
}

func Connect(url string) (*Publisher, error) {
	nc, err := nats.Connect(url)
	if err != nil {
		return nil, fmt.Errorf("events: connect: %w", err)
	}
	return &Publisher{nc: nc}, nil
}

func (p *Publisher) Publish(subject string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("events: marshal: %w", err)
	}
	if err := p.nc.Publish(subject, data); err != nil {
		return fmt.Errorf("events: publish %s: %w", subject, err)
	}
	return nil
}

// Subscription is an interface, not the concrete *nats.Subscription, so
// callers (and their tests) can satisfy it with an in-memory fake instead
// of needing a real NATS connection.
type Subscription interface {
	Unsubscribe() error
}

func (p *Publisher) Subscribe(subject string, handler func(data []byte)) (Subscription, error) {
	sub, err := p.nc.Subscribe(subject, func(msg *nats.Msg) {
		handler(msg.Data)
	})
	if err != nil {
		return nil, fmt.Errorf("events: subscribe %s: %w", subject, err)
	}
	return sub, nil
}

// QueueSubscribe joins queue - NATS delivers each message to exactly one
// member of the group, not every one of them. Use this (not Subscribe)
// for any subject where opay does real work per message: this repo's own
// deploy/k8s/hpa.yaml already defines an HPA for opay, and a plain
// Subscribe fans the same message out to every replica instead of load-
// balancing across them - each extra replica would independently redo the
// same wallet credit/debit, not share the work (only saved from double-
// charging today by an unrelated unique constraint downstream, not by
// design).
func (p *Publisher) QueueSubscribe(subject, queue string, handler func(data []byte)) (Subscription, error) {
	sub, err := p.nc.QueueSubscribe(subject, queue, func(msg *nats.Msg) {
		handler(msg.Data)
	})
	if err != nil {
		return nil, fmt.Errorf("events: queue subscribe %s (queue %s): %w", subject, queue, err)
	}
	return sub, nil
}

func (p *Publisher) Close() {
	p.nc.Close()
}
