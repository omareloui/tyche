package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/omareloui/tyche/internal/idgen"
	"github.com/omareloui/tyche/internal/logger"
	"github.com/omareloui/tyche/internal/models"
	"github.com/omareloui/tyche/internal/parceltrack"
	"github.com/omareloui/tyche/internal/queries"
	"go.uber.org/zap"
)

var (
	// ErrShipmentTaken is a carrier's number tracked already.
	ErrShipmentTaken = errors.New("this tracking number is tracked already")
	// ErrShipmentTxNotFound is a shipment not bought in the transaction.
	ErrShipmentTxNotFound = errors.New("shipment not linked to the transaction")
)

// ShipmentFilter narrows GetShipments; zero values don't filter.
type ShipmentFilter struct {
	// Archived: nil both, else archived ones or live ones only.
	Archived      *bool
	ID            string
	TransactionID string
}

func dbShipmentToShipment(s *queries.Shipment) models.Shipment {
	return models.Shipment{
		ID:            s.ID,
		Carrier:       s.Carrier,
		Number:        s.Number,
		Label:         s.Label,
		TransactionID: s.TransactionID.String,
		ArchivedAt:    timePtr(s.ArchivedAt),
		CreatedAt:     s.CreatedAt,
	}
}

// GetShipments are the shipments matching f, newest first.
func (r *Repository) GetShipments(ctx context.Context, f ShipmentFilter) ([]models.Shipment, error) {
	_, q, err := r.dbFromCtx(ctx)
	if err != nil {
		return nil, err
	}
	var p queries.GetShipmentsParams
	if f.Archived != nil {
		p.Archived = *f.Archived
	}
	if f.ID != "" {
		p.ID = f.ID
	}
	if f.TransactionID != "" {
		p.TransactionID = f.TransactionID
	}
	rows, err := q.GetShipments(ctx, p)
	if err != nil {
		logger.FromCtx(ctx).Error("querying shipments", zap.Error(err))
		return nil, err
	}
	out := make([]models.Shipment, 0, len(rows))
	for _, row := range rows {
		s := dbShipmentToShipment(&row.Shipment)
		switch {
		case row.TxFulfilledAt.Valid:
			s.TxDay = &row.TxFulfilledAt.Time
		case row.TxScheduledTo.Valid:
			s.TxDay = &row.TxScheduledTo.Time
		}
		s.TxDescription = row.TxDescription.String
		if row.CpID.Valid {
			s.Merchant = &models.Counterparty{ID: row.CpID.String, Name: row.CpName.String, Icon: row.CpIcon.String, Color: row.CpColor.String}
		}
		out = append(out, s)
	}
	if err := r.attachParcels(ctx, out); err != nil {
		return nil, err
	}
	return out, nil
}

// attachParcels sets the shipments' carrier names and tracking (shared
// database).
func (r *Repository) attachParcels(ctx context.Context, ss []models.Shipment) error {
	if len(ss) == 0 {
		return nil
	}
	refs := make([]parceltrack.Ref, len(ss))
	for i := range ss {
		refs[i] = ss[i].Ref()
	}
	ps, err := parceltrack.LoadParcels(ctx, r.shared, refs)
	if err != nil {
		logger.FromCtx(ctx).Error("querying the shipments' parcels", zap.Error(err))
		return err
	}
	for i := range ss {
		ss[i].CarrierInfo = parceltrack.CarrierOf(ss[i].Carrier)
		ss[i].Parcel = ps[refs[i]]
	}
	return nil
}

// GetShipment is the shipment, sql.ErrNoRows when gone.
func (r *Repository) GetShipment(ctx context.Context, id string) (*models.Shipment, error) {
	ss, err := r.GetShipments(ctx, ShipmentFilter{ID: id})
	if err != nil {
		return nil, err
	}
	if len(ss) == 0 {
		return nil, sql.ErrNoRows
	}
	return &ss[0], nil
}

// CreateShipment tracks a new parcel, ErrShipmentTaken when it's tracked
// already.
func (r *Repository) CreateShipment(ctx context.Context, s *models.Shipment) error {
	_, q, err := r.dbFromCtx(ctx)
	if err != nil {
		return err
	}
	if _, err := q.GetShipmentByNumber(ctx, queries.GetShipmentByNumberParams{Carrier: s.Carrier, Number: s.Number}); err == nil {
		return ErrShipmentTaken
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	s.ID = idgen.New()
	if err := q.CreateShipment(ctx, queries.CreateShipmentParams{
		ID: s.ID, Carrier: s.Carrier, Number: s.Number, Label: s.Label,
		TransactionID: nullString(s.TransactionID),
	}); err != nil {
		logger.FromCtx(ctx).Error("creating shipment", zap.Error(err))
		return err
	}
	return nil
}

// UpdateShipment saves its label and transaction.
func (r *Repository) UpdateShipment(ctx context.Context, s *models.Shipment) error {
	_, q, err := r.dbFromCtx(ctx)
	if err != nil {
		return err
	}
	return q.UpdateShipment(ctx, queries.UpdateShipmentParams{ID: s.ID, Label: s.Label, TransactionID: nullString(s.TransactionID)})
}

// LinkShipmentToTx sets the transaction the shipment was bought in.
func (r *Repository) LinkShipmentToTx(ctx context.Context, txID, id string) error {
	_, q, err := r.dbFromCtx(ctx)
	if err != nil {
		return err
	}
	n, err := q.SetShipmentTx(ctx, queries.SetShipmentTxParams{ID: id, TransactionID: nullString(txID)})
	if err != nil {
		return err
	}
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// UnlinkShipmentFromTx unlinks the shipment from the transaction.
func (r *Repository) UnlinkShipmentFromTx(ctx context.Context, txID, id string) error {
	_, q, err := r.dbFromCtx(ctx)
	if err != nil {
		return err
	}
	n, err := q.UnlinkShipmentFromTx(ctx, queries.UnlinkShipmentFromTxParams{ID: id, TransactionID: nullString(txID)})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrShipmentTxNotFound
	}
	return nil
}

func (r *Repository) SetShipmentArchived(ctx context.Context, id string, archived bool) error {
	_, q, err := r.dbFromCtx(ctx)
	if err != nil {
		return err
	}
	var at sql.NullTime
	if archived {
		at = sql.NullTime{Time: time.Now().UTC(), Valid: true}
	}
	return q.SetShipmentArchived(ctx, queries.SetShipmentArchivedParams{ID: id, ArchivedAt: at})
}

// DeleteShipment stops tracking the parcel for the user.
func (r *Repository) DeleteShipment(ctx context.Context, id string) error {
	_, q, err := r.dbFromCtx(ctx)
	if err != nil {
		return err
	}
	return q.DeleteShipment(ctx, id)
}

// loadTxShipments sets the shipments bought in each transaction (their
// tracking left to the handler).
func loadTxShipments(ctx context.Context, q *queries.Queries, txs []models.Transaction) error {
	if len(txs) == 0 {
		return nil
	}
	at := make(map[string]int, len(txs))
	ids := make([]string, 0, len(txs))
	for i := range txs {
		ids = append(ids, txs[i].ID)
		at[txs[i].ID] = i
	}
	rows, err := q.GetShipmentsOfTxs(ctx, nullStrings(ids))
	if err != nil {
		logger.FromCtx(ctx).Error("querying the transactions' shipments", zap.Error(err))
		return err
	}
	for _, row := range rows {
		if i, ok := at[row.TransactionID.String]; ok {
			txs[i].Shipments = append(txs[i].Shipments, dbShipmentToShipment(&row))
		}
	}
	return nil
}
