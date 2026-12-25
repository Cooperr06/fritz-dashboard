package collector

import (
	"context"

	"fritz-dashboard/internal/fritz"
	"fritz-dashboard/internal/store"
)

// FritzClient defines the read-only FRITZ!Box client operations used by Collector.
type FritzClient interface {
	GetOnlineMonitor(ctx context.Context) (fritz.OnlineMonitor, error)
	GetByteCounters(ctx context.Context) (fritz.ByteCounters, error)
	GetWANInfo(ctx context.Context) (*fritz.WANInfo, error)
	GetDSLMetrics(ctx context.Context) (fritz.DSLInfo, error)
	GetWLANRadios(ctx context.Context) ([]fritz.WLANRadio, error)
	GetHostList(ctx context.Context) ([]fritz.HostEntry, error)
	GetMeshList(ctx context.Context) (*fritz.MeshList, error)
	GetLANAndDHCP(ctx context.Context) (ethInfo map[string]string, ethStats map[string]string, dhcp map[string]string, err error)
	GetDeviceSnapshot(ctx context.Context) (*fritz.DeviceSnapshot, string, error)
	GetTelephonyWithLocalTime(ctx context.Context, localTime string) *fritz.TelephonySnapshot
	GetHomeautoDevices(ctx context.Context) ([]fritz.HomeautoDevice, bool, error)
}

// EcoStatProvider defines the optional WebUI ecoStat polling operation used by Collector.
type EcoStatProvider interface {
	FetchEcoStat(ctx context.Context) (*fritz.EcoStatSample, error)
}

// CollectorStore defines the persistence operations used by Collector.
type CollectorStore interface {
	LoadSnapshot(ctx context.Context, key string) ([]byte, int64, bool, error)
	SaveSnapshot(ctx context.Context, key string, payload []byte, updatedAt int64) error
	GetLatestTraffic(ctx context.Context) (*store.TrafficSample, error)
	InsertTrafficSample(ctx context.Context, t store.TrafficSample) error
	InsertDSLSample(ctx context.Context, d store.DSLSample) error
	InsertBoxResourceSample(ctx context.Context, r store.BoxResourceSample) error
	InsertWANEvent(ctx context.Context, ev store.WANEvent) error
	InsertWLANSamples(ctx context.Context, samples []store.WLANSample) error
	LoadClientStates(ctx context.Context) (map[string]store.ClientState, error)
	UpsertClientLastSeen(ctx context.Context, activeMACs []string, ts int64) error
	UpsertClientIPs(ctx context.Context, macIPs map[string]string, ts int64) error
	InsertClientPresenceSample(ctx context.Context, c store.ClientPresenceSample) error
	InsertClientEvent(ctx context.Context, ev store.ClientEvent) error
	UpsertDeviceLogs(ctx context.Context, entries []store.DeviceLogInput, seenAt int64) (int, error)
	ComputeRollups(ctx context.Context, now int64) error
	PruneRetention(ctx context.Context, now int64, cfg store.RetentionConfig) error
}

var (
	_ FritzClient     = (*fritz.Client)(nil)
	_ EcoStatProvider = (*fritz.EcoStatClient)(nil)
	_ CollectorStore  = (*store.Store)(nil)
)
