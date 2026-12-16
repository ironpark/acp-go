package acp2

import (
	"context"
	"slices"

	"github.com/ironpark/acp-go/internal/acpconn"
	schema "github.com/ironpark/acp-go/schema/v2"
)

// QuotaStatus returns the agent's quota as this connection last saw it: the
// answer to the latest [ClientSideConnection.GetQuotaStatus] or the latest
// quota/status_update notification, whichever arrived last, or nil before
// either. Each is a complete snapshot, so a pool or meter missing from it no
// longer applies. The value is shared, so do not modify it.
//
// The notification is recorded whether or not the client implements
// [QuotaStatusListener].
//
// Experimental: quota is not part of the stable protocol yet.
func (c *ClientSideConnection) QuotaStatus() *QuotaStatusResponse { return c.quotaStatus.Load() }

// getQuotaStatus sends quota/status and records the answer. The generated
// [ClientSideConnection.GetQuotaStatus] goes through it.
func (c *ClientSideConnection) getQuotaStatus(ctx context.Context, params *QuotaStatusRequest) (*QuotaStatusResponse, error) {
	response, err := acpconn.Call[QuotaStatusResponse](ctx, c.conn, schema.AgentMethodsQuotaStatus, params)
	if err == nil && response != nil {
		c.recordQuotaStatus(response.Pools, response.Meta)
	}
	return response, err
}

// quotaStatusUpdate records a quota/status_update and hands it to the client
// when it is a [QuotaStatusListener]. The generated dispatch routes the
// notification here.
func (c *ClientSideConnection) quotaStatusUpdate(ctx context.Context, n *QuotaStatusUpdateNotification) error {
	c.recordQuotaStatus(n.Pools, n.Meta)
	if h, ok := c.client.(QuotaStatusListener); ok {
		return h.QuotaStatusUpdate(ctx, n)
	}
	return nil
}

// recordQuotaStatus stores a copy of a reported snapshot for QuotaStatus, so
// the caller's later changes to its pools do not reach it.
func (c *ClientSideConnection) recordQuotaStatus(pools []QuotaPool, meta Meta) {
	c.quotaStatus.Store(&QuotaStatusResponse{Pools: slices.Clone(pools), Meta: meta})
}
