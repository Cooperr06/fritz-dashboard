package fritz

import "errors"

// ErrActionNotAllowed is returned when a SOAP call attempts to invoke any
// service/action pair that is not in the compile-time read-only allowlist.
var ErrActionNotAllowed = errors.New("fritz: SOAP action is not in the read-only allowlist")

// allowedTR064 is the immutable compile-time allowlist of strictly read-only TR-064 actions.
// Never add mutating actions to this map.
var allowedTR064 = map[string]map[string]struct{}{
	"urn:dslforum-org:service:DeviceInfo:1": {
		"GetInfo":         {},
		"GetDeviceLog":    {},
		"GetSecurityPort": {},
	},
	"urn:dslforum-org:service:LANConfigSecurity:1": {
		"X_AVM-DE_GetCurrentUser": {},
	},
	"urn:dslforum-org:service:UserInterface:1": {
		"GetInfo":          {},
		"X_AVM-DE_GetInfo": {},
	},
	"urn:dslforum-org:service:Time:1": {
		"GetInfo": {},
	},
	"urn:dslforum-org:service:WANCommonInterfaceConfig:1": {
		"GetCommonLinkProperties":            {},
		"X_AVM-DE_GetActiveProvider":         {},
		"X_AVM-DE_GetAddonInfos":             {},
		"X_AVM-DE_GetOnlineMonitor":          {},
		"X_AVM-DE_GetFallbackProtectionInfo": {},
	},
	"urn:dslforum-org:service:WANDSLInterfaceConfig:1": {
		"GetInfo":                     {},
		"GetStatisticsTotal":          {},
		"X_AVM-DE_GetDSLInfo":         {},
		"X_AVM-DE_GetDSLDiagnoseInfo": {},
	},
	"urn:dslforum-org:service:WANPPPConnection:1": {
		"GetInfo":                       {},
		"GetStatusInfo":                 {},
		"GetExternalIPAddress":          {},
		"GetPortMappingNumberOfEntries": {},
		"GetGenericPortMappingEntry":    {},
	},
	"urn:dslforum-org:service:WANIPConnection:1": {
		"GetInfo":                       {},
		"GetStatusInfo":                 {},
		"GetExternalIPAddress":          {},
		"GetPortMappingNumberOfEntries": {},
		"GetGenericPortMappingEntry":    {},
	},
	"urn:dslforum-org:service:Hosts:1": {
		"X_AVM-DE_GetHostListPath":  {},
		"X_AVM-DE_GetMeshListPath":  {},
		"X_AVM-DE_GetChangeCounter": {},
	},
	"urn:dslforum-org:service:WLANConfiguration:1": wlanAllowedActions(),
	"urn:dslforum-org:service:WLANConfiguration:2": wlanAllowedActions(),
	"urn:dslforum-org:service:WLANConfiguration:3": wlanAllowedActions(),
	"urn:dslforum-org:service:WLANConfiguration:4": wlanAllowedActions(),
	"urn:dslforum-org:service:LANEthernetInterfaceConfig:1": {
		"GetInfo":       {},
		"GetStatistics": {},
	},
	"urn:dslforum-org:service:LANHostConfigManagement:1": {
		"GetInfo": {},
	},
	"urn:dslforum-org:service:X_AVM-DE_HostFilter:1": {
		"GetFilterProfiles": {},
	},
	"urn:dslforum-org:service:X_AVM-DE_RemoteAccess:1": {
		"GetInfo":     {},
		"GetDDNSInfo": {},
	},
	"urn:dslforum-org:service:X_AVM-DE_MyFritz:1": {
		"GetInfo": {},
	},
	"urn:dslforum-org:service:X_AVM-DE_OnTel:1": {
		"GetCallList":        {},
		"GetDECTHandsetList": {},
		"GetDeflections":     {},
	},
	"urn:dslforum-org:service:X_VoIP:1": {
		"X_AVM-DE_GetNumbers": {},
		"X_AVM-DE_GetClients": {},
	},
	"urn:dslforum-org:service:X_AVM-DE_Dect:1": {
		"GetNumberOfDectEntries": {},
		"GetGenericDectEntry":    {},
	},
	"urn:dslforum-org:service:X_AVM-DE_TAM:1": {
		"GetList": {},
	},
	"urn:dslforum-org:service:X_AVM-DE_Homeauto:1": {
		"GetGenericDeviceInfos": {},
	},
	"urn:dslforum-org:service:X_AVM-DE_Storage:1": {
		"GetInfo": {},
	},
	"urn:dslforum-org:service:X_AVM-DE_UPnP:1": {
		"GetInfo": {},
	},
	"urn:dslforum-org:service:X_AVM-DE_WebDAVClient:1": {
		"GetInfo": {},
	},
	"urn:dslforum-org:service:X_AVM-DE_Auth:1": {
		"GetInfo": {},
	},
	"urn:dslforum-org:service:X_AVM-DE_Homeplug:1": {
		"GetNumberOfDeviceEntries": {},
		"GetGenericDeviceEntry":    {},
	},
	"urn:dslforum-org:service:ManagementServer:1": {
		"GetInfo": {},
	},
	"urn:dslforum-org:service:WANEthernetLinkConfig:1": {
		"GetEthernetLinkStatus": {},
	},
}

func wlanAllowedActions() map[string]struct{} {
	return map[string]struct{}{
		"GetInfo":                        {},
		"GetChannelInfo":                 {},
		"GetPacketStatistics":            {},
		"GetTotalAssociations":           {},
		"X_AVM-DE_GetWLANDeviceListPath": {},
		"X_AVM-DE_GetWLANExtInfo":        {},
		"X_AVM-DE_GetNightControl":       {},
		"X_AVM-DE_GetWPSInfo":            {},
		"X_AVM-DE_GetIPTVOptimized":      {},
	}
}

// allowedIGD is the immutable compile-time allowlist of strictly read-only UPnP IGD/IGD2 actions.
var allowedIGD = map[string]map[string]struct{}{
	"urn:schemas-upnp-org:service:WANCommonInterfaceConfig:1": {
		"GetAddonInfos":            {},
		"X_AVM_DE_GetDsliteStatus": {},
	},
	"urn:schemas-upnp-org:service:WANIPConnection:2": {
		"GetExternalIPAddress":            {},
		"X_AVM_DE_GetExternalIPv6Address": {},
		"X_AVM_DE_GetIPv6Prefix":          {},
		"X_AVM_DE_GetDNSServer":           {},
		"X_AVM_DE_GetIPv6DNSServer":       {},
	},
	"urn:schemas-upnp-org:service:WANIPv6FirewallControl:1": {
		"GetFirewallStatus": {},
	},
}

// IsAllowedTR064 returns true only if (serviceType, action) is in the read-only TR-064 allowlist.
func IsAllowedTR064(serviceType, action string) bool {
	actions, ok := allowedTR064[serviceType]
	if !ok {
		return false
	}
	_, ok = actions[action]
	return ok
}

// IsAllowedIGD returns true only if (serviceType, action) is in the read-only UPnP IGD/IGD2 allowlist.
func IsAllowedIGD(serviceType, action string) bool {
	actions, ok := allowedIGD[serviceType]
	if !ok {
		return false
	}
	_, ok = actions[action]
	return ok
}
