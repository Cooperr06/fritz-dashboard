package api

import (
	"context"
	"net/http"

	"fritz-dashboard/internal/auth"
	"fritz-dashboard/internal/collector"
	"fritz-dashboard/internal/store"
)

// APIStore defines the read-only persistence operations used by HTTP handlers.
type APIStore interface {
	LoadSnapshot(ctx context.Context, key string) ([]byte, int64, bool, error)
	GetLatestTraffic(ctx context.Context) (*store.TrafficSample, error)
	GetRecentTrafficSamples(ctx context.Context, limit int) ([]store.TrafficSample, error)
	GetVolume24h(ctx context.Context, now int64) (int64, int64, error)
	GetLatestDSL(ctx context.Context) (*store.DSLSample, error)
	GetLatestResource(ctx context.Context) (*store.BoxResourceSample, error)
	QueryDeviceLogs(ctx context.Context, category, query string, limit, offset int) ([]store.DeviceLogRow, int, error)
	QueryDeviceLogsSorted(ctx context.Context, category, query, sortBy, sortDir string, limit, offset int) ([]store.DeviceLogRow, int, error)
	GetRecentWANEvents(ctx context.Context, limit int) ([]store.WANEvent, error)
	QueryTrafficSeries(ctx context.Context, fromTS, toTS int64) ([]store.TrafficPoint, string, error)
	QueryDailyVolume(ctx context.Context, fromTS, toTS int64) ([]store.DailyVolume, error)
	GetWANEventsSince(ctx context.Context, fromTS int64, limit int) ([]store.WANEvent, error)
	QueryDSLSeries(ctx context.Context, fromTS, toTS int64) ([]store.DSLSample, error)
	QueryPresenceSeries(ctx context.Context, fromTS, toTS int64) ([]store.ClientPresenceSample, error)
	GetRecentClientEvents(ctx context.Context, limit int) ([]store.ClientEvent, error)
	QueryWLANAssociationsSeries(ctx context.Context, fromTS, toTS int64) ([]store.WLANAssociationPoint, error)
	QueryResourceSeries(ctx context.Context, fromTS, toTS int64) ([]store.BoxResourceSample, error)
	GetClientEventsByMAC(ctx context.Context, mac string, limit int) ([]store.ClientEvent, error)
	GetClientIPHistory(ctx context.Context, mac string, sinceTS int64, limit int) ([]store.ClientIPHistoryEntry, error)
}

// CollectorStatus exposes read-only collector tier health and feature availability.
type CollectorStatus interface {
	Health() []collector.TierHealth
	DSLAvailable() bool
	EcoStatAvailable() bool
}

// SessionAuthenticator defines the auth HTTP handlers and middleware used by Server.
type SessionAuthenticator interface {
	HandleLogin(w http.ResponseWriter, r *http.Request)
	HandleLogout(w http.ResponseWriter, r *http.Request)
	HandleMe(w http.ResponseWriter, r *http.Request)
	RequireAuth(next http.Handler) http.Handler
	ValidateSession(ctx context.Context, rawToken string) bool
}

// StreamHub defines the SSE subscription source used by handleStream.
type StreamHub interface {
	Subscribe() (<-chan collector.Event, func())
}

var (
	_ APIStore             = (*store.Store)(nil)
	_ CollectorStatus      = (*collector.Collector)(nil)
	_ SessionAuthenticator = (*auth.Manager)(nil)
	_ StreamHub            = (*collector.Hub)(nil)
)
