# FRITZ!Box Read-Only API Specification

Reference specification verified against **FRITZ!OS `8.55` (`259.08.55`)** SCPD schemas. All endpoints and actions listed here are strictly **read-only**.

> **Placeholder convention:** `<FRITZ_HOST>` denotes the router hostname or LAN address (e.g. `fritz.box` or `<lan-ip>`).

---

## 1. Strict Read-Only TR-064 Allowlist

- **Transport:** `https://<FRITZ_HOST>:49443` (self-signed TLS; optional SHA-256 leaf pinning via `FRITZ_TLS_FINGERPRINT`)
- **Authentication:** HTTP Digest Auth (`MD5` or `SHA-256`, with or without `qop="auth"`)
- **Enforcement:** The Go TR-064 client checks every `(serviceType, action)` pair against a compile-time allowlist before issuing any HTTP request.

| Service Type (`urn:dslforum-org:service:...`) | Default Control URL | Action | Input Args | Key Output Fields |
| --- | --- | --- | --- | --- |
| `DeviceInfo:1` | `/upnp/control/deviceinfo` | `GetInfo` | — | `NewManufacturerName`, `NewManufacturerOUI`, `NewModelName`, `NewDescription`, `NewProductClass`, `NewSerialNumber`, `NewSoftwareVersion`, `NewHardwareVersion`, `NewSpecVersion`, `NewProvisioningCode`, `NewUpTime`, `NewDeviceLog` |
| `DeviceInfo:1` | `/upnp/control/deviceinfo` | `GetDeviceLog` | — | `NewDeviceLog` |
| `DeviceInfo:1` | `/upnp/control/deviceinfo` | `GetSecurityPort` | — | `NewSecurityPort` |
| `LANConfigSecurity:1` | `/upnp/control/lanconfigsecurity` | `X_AVM-DE_GetCurrentUser` | — | `NewX_AVM-DE_CurrentUsername`, `NewX_AVM-DE_CurrentUserRights` |
| `UserInterface:1` | `/upnp/control/userif` (fallback `/upnp/control/userinterface`) | `GetInfo` | — | `NewUpgradeAvailable`, `NewVersion`, `NewInfoURL`, `NewUpdateState`, `NewX_AVM-DE_Version`, `NewX_AVM-DE_InfoURL`, `NewX_AVM-DE_UpdateState`, `NewX_AVM-DE_BuildType` |
| `UserInterface:1` | `/upnp/control/userif` (fallback `/upnp/control/userinterface`) | `X_AVM-DE_GetInfo` | — | `NewX_AVM-DE_AutoUpdateMode`, `NewX_AVM-DE_UpdateTime`, `NewX_AVM-DE_LastFwVersion`, `NewX_AVM-DE_CurrentFwVersion`, `NewX_AVM-DE_UpdateSuccessful` |
| `Time:1` | `/upnp/control/time` | `GetInfo` | — | `NewNTPServer1`, `NewNTPServer2`, `NewCurrentLocalTime`, `NewLocalTimeZone`, `NewLocalTimeZoneName`, `NewDaylightSavingsUsed` |
| `WANCommonInterfaceConfig:1` | `/upnp/control/wancommonifconfig1` | `GetCommonLinkProperties` | — | `NewWANAccessType`, `NewLayer1UpstreamMaxBitRate`, `NewLayer1DownstreamMaxBitRate`, `NewPhysicalLinkStatus`, `NewX_AVM-DE_DownstreamCurrentUtilization`, `NewX_AVM-DE_UpstreamCurrentUtilization`, `NewX_AVM-DE_DownstreamCurrentMaxSpeed`, `NewX_AVM-DE_UpstreamCurrentMaxSpeed` |
| `WANCommonInterfaceConfig:1` | `/upnp/control/wancommonifconfig1` | `X_AVM-DE_GetActiveProvider` | — | `NewX_AVM-DE_Provider` |
| `WANCommonInterfaceConfig:1` | `/upnp/control/wancommonifconfig1` | `X_AVM-DE_GetAddonInfos` | — | `NewByteSendRate`, `NewByteReceiveRate`, `NewPacketSendRate`, `NewPacketReceiveRate`, `NewTotalBytesSent`, `NewTotalBytesReceived`, `NewX_AVM_DE_TotalBytesSent64`, `NewX_AVM_DE_TotalBytesReceived64`, `NewAutoDisconnectTime`, `NewIdleDisconnectTime` |
| `WANCommonInterfaceConfig:1` | `/upnp/control/wancommonifconfig1` | `X_AVM-DE_GetOnlineMonitor` | `NewSyncGroupIndex` | `NewTotalNumberSyncGroups`, `NewSyncGroupName`, `NewSyncGroupMode`, `Newmax_ds`, `Newmax_us`, `Newds_current_bps`, `Newmc_current_bps`, `Newus_current_bps`, `Newprio_realtime_bps`, `Newprio_high_bps`, `Newprio_default_bps`, `Newprio_low_bps` |
| `WANCommonInterfaceConfig:1` | `/upnp/control/wancommonifconfig1` | `X_AVM-DE_GetFallbackProtectionInfo` | — | `NewX_AVM-DE_FallbackMode`, `NewX_AVM-DE_FallbackActive`, `NewX_AVM-DE_PrimaryAccess`, `NewX_AVM-DE_SecondaryAccess` |
| `WANEthernetLinkConfig:1` | `/upnp/control/wanethlinkconfig1` | `GetEthernetLinkStatus` | — | `NewEthernetLinkStatus` |
| `WANDSLInterfaceConfig:1` | `/upnp/control/wandslifconfig1` | `GetInfo` | — | `NewEnable`, `NewStatus`, `NewDataPath`, `NewUpstreamCurrRate`, `NewDownstreamCurrRate`, `NewUpstreamMaxRate`, `NewDownstreamMaxRate`, `NewUpstreamNoiseMargin`, `NewDownstreamNoiseMargin`, `NewUpstreamAttenuation`, `NewDownstreamAttenuation`, `NewUpstreamPower`, `NewDownstreamPower`, `NewATURVendor`, `NewATURCountry`, `NewUpstreamDelay`, `NewDownstreamDelay`, `NewModulationType` |
| `WANDSLInterfaceConfig:1` | `/upnp/control/wandslifconfig1` | `GetStatisticsTotal` | — | `NewReceiveBlocks`, `NewTransmitBlocks`, `NewCellDelin`, `NewLinkRetrain`, `NewInitErrors`, `NewInitTimeouts`, `NewLossOfFraming`, `NewErroredSecs`, `NewSeverelyErroredSecs`, `NewFECErrors`, `NewATUCFECErrors`, `NewHECErrors`, `NewATUCHECErrors`, `NewCRCErrors`, `NewATUCCRCErrors` |
| `WANDSLInterfaceConfig:1` | `/upnp/control/wandslifconfig1` | `X_AVM-DE_GetDSLInfo` | — | `NewSNRGds`, `NewSNRGus`, `NewSNRpsds`, `NewSNRpsus`, `NewSNRMTds`, `NewSNRMTus`, `NewLATNds`, `NewLATNus`, `NewFECErrors`, `NewCRCErrors`, `NewLinkStatus`, `NewModulationType`, `NewCurrentProfile`, `NewUpstreamCurrRate`, `NewDownstreamCurrRate`, `NewUpstreamMaxRate`, `NewDownstreamMaxRate`, `NewUpstreamNoiseMargin`, `NewDownstreamNoiseMargin`, `NewUpstreamAttenuation`, `NewDownstreamAttenuation`, `NewUpstreamPower`, `NewDownstreamPower`, `NewATURVendor`, `NewATURCountry` |
| `WANDSLInterfaceConfig:1` | `/upnp/control/wandslifconfig1` | `X_AVM-DE_GetDSLDiagnoseInfo` | — | `NewX_AVM-DE_DSLDiagnoseState`, `NewX_AVM-DE_CableNokDistance`, `NewX_AVM-DE_DSLLastDiagnoseTime`, `NewX_AVM-DE_DSLSignalLossTime`, `NewX_AVM-DE_DSLActive`, `NewX_AVM-DE_DSLSync` |
| `WANPPPConnection:1` | `/upnp/control/wanpppconn1` | `GetInfo` | — | `NewEnable`, `NewConnectionStatus`, `NewPossibleConnectionTypes`, `NewConnectionType`, `NewName`, `NewUptime`, `NewUpstreamMaxBitRate`, `NewDownstreamMaxBitRate`, `NewLastConnectionError`, `NewIdleDisconnectTime`, `NewExternalIPAddress`, `NewDNSServers`, `NewMACAddress`, `NewRouteProtocolRx`, `NewX_AVM-DE_IPv6ConnectionStatus`, `NewX_AVM-DE_IPv6Uptime` |
| `WANPPPConnection:1` | `/upnp/control/wanpppconn1` | `GetStatusInfo` | — | `NewConnectionStatus`, `NewLastConnectionError`, `NewUptime` |
| `WANPPPConnection:1` | `/upnp/control/wanpppconn1` | `GetExternalIPAddress` | — | `NewExternalIPAddress` |
| `WANPPPConnection:1` | `/upnp/control/wanpppconn1` | `GetPortMappingNumberOfEntries` | — | `NewPortMappingNumberOfEntries` |
| `WANPPPConnection:1` | `/upnp/control/wanpppconn1` | `GetGenericPortMappingEntry` | `NewPortMappingIndex` | `NewRemoteHost`, `NewExternalPort`, `NewProtocol`, `NewInternalPort`, `NewInternalClient`, `NewEnabled`, `NewPortMappingDescription`, `NewLeaseDuration` |
| `WANIPConnection:1` | `/upnp/control/wanipconnection1` | `GetInfo` | — | Same read-only connection info fields as `WANPPPConnection:1` (used for Fiber/Cable/DHCP/IP-Client) |
| `WANIPConnection:1` | `/upnp/control/wanipconnection1` | `GetStatusInfo` | — | `NewConnectionStatus`, `NewLastConnectionError`, `NewUptime` |
| `WANIPConnection:1` | `/upnp/control/wanipconnection1` | `GetExternalIPAddress` | — | `NewExternalIPAddress` |
| `WANIPConnection:1` | `/upnp/control/wanipconnection1` | `GetPortMappingNumberOfEntries` | — | `NewPortMappingNumberOfEntries` |
| `WANIPConnection:1` | `/upnp/control/wanipconnection1` | `GetGenericPortMappingEntry` | `NewPortMappingIndex` | `NewRemoteHost`, `NewExternalPort`, `NewProtocol`, `NewInternalPort`, `NewInternalClient`, `NewEnabled`, `NewPortMappingDescription`, `NewLeaseDuration` |
| `Hosts:1` | `/upnp/control/hosts` | `X_AVM-DE_GetHostListPath` | — | `NewX_AVM-DE_HostListPath` |
| `Hosts:1` | `/upnp/control/hosts` | `X_AVM-DE_GetMeshListPath` | — | `NewX_AVM-DE_MeshListPath` |
| `Hosts:1` | `/upnp/control/hosts` | `X_AVM-DE_GetChangeCounter` | — | `NewX_AVM-DE_ChangeCounter` |
| `WLANConfiguration:1..4` | `/upnp/control/wlanconfig1..4` | `GetInfo` | — | `NewEnable`, `NewStatus`, `NewMaxBitRate`, `NewChannel`, `NewSSID`, `NewBeaconType`, `NewStandard`, `NewBSSID`, `NewX_AVM-DE_FrequencyBand` (fallback `NewFrequencyBand`), `NewMACAddressControlEnabled`, `NewWLANGlobalEnable` |
| `WLANConfiguration:1..4` | `/upnp/control/wlanconfig1..4` | `GetChannelInfo` | — | `NewChannel`, `NewPossibleChannels`, `NewX_AVM-DE_AutoChannelEnabled`, `NewX_AVM-DE_FrequencyBand` |
| `WLANConfiguration:1..4` | `/upnp/control/wlanconfig1..4` | `GetPacketStatistics` | — | `NewTotalPacketsSent`, `NewTotalPacketsReceived` |
| `WLANConfiguration:1..4` | `/upnp/control/wlanconfig1..4` | `GetTotalAssociations` | — | `NewTotalAssociations` |
| `WLANConfiguration:1..4` | `/upnp/control/wlanconfig1..4` | `X_AVM-DE_GetWLANDeviceListPath` | — | `NewX_AVM-DE_WLANDeviceListPath` |
| `WLANConfiguration:1..4` | `/upnp/control/wlanconfig1..4` | `X_AVM-DE_GetWLANExtInfo` | — | `NewX_AVM-DE_APEnabled`, `NewX_AVM-DE_APType`, `NewX_AVM-DE_NoForcedOff`, `NewX_AVM-DE_UserIsolation`, `NewX_AVM-DE_EncryptionMode` (fallback `NewX_AVM-DE_EncryptionModes`), `NewX_AVM-DE_FrequencyBand`, `NewX_AVM-DE_TimeRemain`, `NewX_AVM-DE_NoEC`, `NewX_AVM-DE_PMF` |
| `WLANConfiguration:1..4` | `/upnp/control/wlanconfig1..4` | `X_AVM-DE_GetNightControl` | — | `NewNightControl`, `NewNightTimeControlNoForcedOff` |
| `WLANConfiguration:1..4` | `/upnp/control/wlanconfig1..4` | `X_AVM-DE_GetWPSInfo` | — | `NewX_AVM-DE_WPSMode`, `NewX_AVM-DE_WPSStatus` |
| `WLANConfiguration:1..4` | `/upnp/control/wlanconfig1..4` | `X_AVM-DE_GetIPTVOptimized` | — | `NewX_AVM-DE_IPTVoptimize` |
| `LANEthernetInterfaceConfig:1` | `/upnp/control/lanethernetifcfg` (fallback `/upnp/control/lanethernetifconfig`) | `GetInfo` | — | `NewEnable`, `NewStatus`, `NewMACAddress`, `NewMaxBitRate`, `NewDuplexMode` |
| `LANEthernetInterfaceConfig:1` | `/upnp/control/lanethernetifcfg` (fallback `/upnp/control/lanethernetifconfig`) | `GetStatistics` | — | `NewBytesSent`, `NewBytesReceived`, `NewPacketsSent`, `NewPacketsReceived` |
| `LANHostConfigManagement:1` | `/upnp/control/lanhostconfigmgm` | `GetInfo` | — | `NewDHCPServerConfigurable`, `NewDHCPRelay`, `NewMinAddress`, `NewMaxAddress`, `NewReservedAddresses`, `NewDHCPServerEnable`, `NewDNSServers`, `NewDomainName`, `NewIPRouters`, `NewSubnetMask` |
| `X_AVM-DE_HostFilter:1` | `/upnp/control/x_hostfilter` | `GetFilterProfiles` | — | `NewProfileList` (XML string of parental/filter profiles) |
| `X_AVM-DE_RemoteAccess:1` | `/upnp/control/x_remote` | `GetInfo` | — | `NewEnabled`, `NewPort`, `NewLetsEncryptEnabled`, `NewLetsEncryptState` (`NewUsername` is intentionally never read/stored) |
| `X_AVM-DE_RemoteAccess:1` | `/upnp/control/x_remote` | `GetDDNSInfo` | — | `NewEnabled`, `NewProviderName`, `NewUpdateURL`, `NewDomain`, `NewStatusIPv4`, `NewStatusIPv6`, `NewMode`, `NewServerIPv4`, `NewServerIPv6` (`NewUsername` is intentionally never read/stored) |
| `X_AVM-DE_MyFritz:1` | `/upnp/control/x_myfritz` | `GetInfo` | — | `NewEnabled`, `NewDynDNSName`, `NewPort`, `NewDeviceRegistered`, `NewState` |
| `X_AVM-DE_OnTel:1` | `/upnp/control/x_contact` | `GetCallList` | — | `NewCallListURL` |
| `X_AVM-DE_OnTel:1` | `/upnp/control/x_contact` | `GetDECTHandsetList` | — | `NewDectIDList` |
| `X_AVM-DE_OnTel:1` | `/upnp/control/x_contact` | `GetDeflections` | — | `NewDeflectionList` (XML string of call forwarding rules) |
| `X_VoIP:1` | `/upnp/control/x_voip` | `X_AVM-DE_GetNumbers` | — | `NewNumberList` (XML string) |
| `X_VoIP:1` | `/upnp/control/x_voip` | `X_AVM-DE_GetClients` | — | `NewX_AVM-DE_ClientList` (XML string; client credentials are intentionally ignored) |
| `X_AVM-DE_Dect:1` | `/upnp/control/x_dect` | `GetNumberOfDectEntries` | — | `NewNumberOfEntries` |
| `X_AVM-DE_Dect:1` | `/upnp/control/x_dect` | `GetGenericDectEntry` | `NewIndex` | `NewID`, `NewActive`, `NewName`, `NewModel`, `NewUpdateAvailable`, `NewUpdateSuccessful`, `NewUpdateInfo` |
| `X_AVM-DE_TAM:1` | `/upnp/control/x_tam` | `GetList` | — | `NewTAMList` (XML string) |
| `X_AVM-DE_Homeauto:1` | `/upnp/control/x_homeauto` | `GetGenericDeviceInfos` | `NewIndex` | `NewAIN`, `NewDeviceId`, `NewFunctionBitMask`, `NewFirmwareVersion`, `NewManufacturer`, `NewProductName`, `NewDeviceName`, `NewPresent`, `NewMultimeterIsEnabled`, `NewMultimeterPower`, `NewMultimeterEnergy`, `NewTemperatureIsEnabled`, `NewTemperatureCelsius`, `NewTemperatureOffset`, `NewSwitchIsEnabled`, `NewSwitchState`, `NewSwitchMode`, `NewSwitchLock`, `NewHkrIsEnabled`, `NewHkrIsTemperature`, `NewHkrSetVentilStatus`, `NewHkrSetTemperature`, `NewHkrComfortTemperature`, `NewHkrReduceTemperature` |
| `X_AVM-DE_Storage:1` | `/upnp/control/x_storage` | `GetInfo` | — | `NewFTPEnable`, `NewFTPStatus`, `NewSMBEnable`, `NewFTPWANEnable`, `NewFTPWANSSLOnly`, `NewFTPWANPort` |
| `X_AVM-DE_UPnP:1` | `/upnp/control/x_upnp` | `GetInfo` | — | `NewEnable`, `NewUPnPMediaServer` |
| `X_AVM-DE_WebDAVClient:1` | `/upnp/control/x_webdav` | `GetInfo` | — | `NewEnable`, `NewMountpointName` (`NewHostURL` and `NewUsername` are intentionally never read/stored) |
| `X_AVM-DE_Auth:1` | `/upnp/control/x_auth` | `GetInfo` | — | `NewEnabled` |
| `X_AVM-DE_Homeplug:1` | `/upnp/control/x_homeplug` | `GetNumberOfDeviceEntries` | — | `NewNumberOfEntries` |
| `X_AVM-DE_Homeplug:1` | `/upnp/control/x_homeplug` | `GetGenericDeviceEntry` | `NewIndex` | `NewMACAddress`, `NewActive`, `NewDeviceName`, `NewModel`, `NewUpdateAvailable` |
| `ManagementServer:1` | `/upnp/control/mgmsrv` | `GetInfo` | — | `NewUpgradesManaged`, `NewPeriodicInformEnable` (`NewURL` and `NewUsername` are intentionally never read/stored) |

> **Explicitly forbidden mutating actions (NEVER allowlist):**
> `Reboot`, `FactoryReset`, `SetEnable`, `SetSecurityKeys`, `ForceTermination`, `RequestConnection`, `AddPortMapping`, `DeletePortMapping`, `X_AVM-DE_WakeOnLANByMACAddress`, `SetSwitch`, `SetHkrTSoll`, `SetConfig`, and any `Set*` / `Add*` / `Delete*` / `Create*` / `Reset*` / `Update*` action.

---

## 2. Strict Read-Only UPnP IGD / IGD2 Allowlist

- **Transport:** `http://<FRITZ_HOST>:49000` (unauthenticated LAN status endpoints)

| Control URL | Service Type | Action | Key Output Fields |
| --- | --- | --- | --- |
| `/igd2upnp/control/WANCommonIFC1` (fallback `/igdupnp/control/WANCommonIFC1`) | `urn:schemas-upnp-org:service:WANCommonInterfaceConfig:1` | `GetAddonInfos` | `NewByteSendRate`, `NewByteReceiveRate`, `NewX_AVM_DE_TotalBytesSent64`, `NewX_AVM_DE_TotalBytesReceived64`, `NewDNSServer1`, `NewDNSServer2`, `NewX_AVM_DE_WANAccessType` |
| `/igd2upnp/control/WANCommonIFC1` (fallback `/igdupnp/control/WANCommonIFC1`) | `urn:schemas-upnp-org:service:WANCommonInterfaceConfig:1` | `X_AVM_DE_GetDsliteStatus` | `NewX_AVM_DE_DsliteStatus` |
| `/igd2upnp/control/WANIPConn2` (fallback `/igd2upnp/control/WANIPConn1`) | `urn:schemas-upnp-org:service:WANIPConnection:2` | `GetExternalIPAddress` | `NewExternalIPAddress` |
| `/igd2upnp/control/WANIPConn2` (fallback `/igd2upnp/control/WANIPConn1`) | `urn:schemas-upnp-org:service:WANIPConnection:2` | `X_AVM_DE_GetExternalIPv6Address` | `NewExternalIPv6Address`, `NewPrefixLength`, `NewValidLifetime`, `NewPreferedLifetime` |
| `/igd2upnp/control/WANIPConn2` (fallback `/igd2upnp/control/WANIPConn1`) | `urn:schemas-upnp-org:service:WANIPConnection:2` | `X_AVM_DE_GetIPv6Prefix` | `NewIPv6Prefix`, `NewPrefixLength`, `NewValidLifetime`, `NewPreferedLifetime` |
| `/igd2upnp/control/WANIPConn2` (fallback `/igd2upnp/control/WANIPConn1`) | `urn:schemas-upnp-org:service:WANIPConnection:2` | `X_AVM_DE_GetDNSServer` | `NewIPv4DNSServer1`, `NewIPv4DNSServer2` |
| `/igd2upnp/control/WANIPConn2` (fallback `/igd2upnp/control/WANIPConn1`) | `urn:schemas-upnp-org:service:WANIPConnection:2` | `X_AVM_DE_GetIPv6DNSServer` | `NewIPv6DNSServer1`, `NewIPv6DNSServer2`, `NewValidLifetime` |
| `/igd2upnp/control/WANIPv6Firewall1` | `urn:schemas-upnp-org:service:WANIPv6FirewallControl:1` | `GetFirewallStatus` | `FirewallEnabled` (fallback `NewFirewallEnabled`), `InboundPinholeAllowed` (fallback `NewInboundPinholeAllowed`) |

---

## 3. Secondary XML / JSON Path Formats

Several TR-064 actions return a relative path containing a temporary router session token. All secondary downloads must pass through the SSRF-guarded `FetchPath` helper (hostname must equal `FRITZ_HOST`; cross-host redirects disabled).

| Path Pattern | Format | Key Elements / Fields |
| --- | --- | --- |
| `hostlist.lua` (`NewX_AVM-DE_HostListPath`) | XML (`<List><Item>...</Item></List>`) | `Index`, `IPAddress`, `AddressSource`, `LeaseTimeRemaining`, `MACAddress`, `InterfaceType`, `Active`, `HostName`, `X_AVM-DE_FriendlyName`, `X_AVM-DE_Guest`, `X_AVM-DE_VPN`, `X_AVM-DE_Port`, `X_AVM-DE_Speed`, `X_AVM-DE_UpdateAvailable`, `X_AVM-DE_Disallow` |
| `meshlist.lua` (`NewX_AVM-DE_MeshListPath`) | JSON (`{"schema_version": ..., "nodes": [...]}`) | `uid`, `device_name`, `device_friendly_name`, `device_vendor_class_id`, `device_model`, `device_mac_address` (with legacy `device_mac` fallback; master may report `"0"` placeholder), `ip_address`, `is_meshed`, `mesh_role`, `node_interfaces[]` (`type`, `name`, `mac_address`, `op_mode`, `node_links[]` with `state`, `cur_data_rate_rx`, `cur_data_rate_tx`, `max_data_rate_rx`, `max_data_rate_tx`) |
| `wlan_list.lua` (`NewX_AVM-DE_WLANDeviceListPath`) | XML (`<List><Item>...</Item></List>`) | `AssociatedDeviceIndex`, `AssociatedDeviceMACAddress`, `AssociatedDeviceIPAddress`, `AssociatedDeviceAuthState`, `X_AVM-DE_Speed`, `X_AVM-DE_SpeedRX`, `X_AVM-DE_ChannelWidth`, `X_AVM-DE_SignalStrength` |
| `calllist.lua` (`NewCallListURL`) | XML (`<root><Call>...</Call></root>`) | `Id`, `Type` (1=in, 2=missed, 3=out, 9=active in, 10=rejected, 11=active out), `Caller`, `Called`, `CalledNumber`, `Name`, `Numbertype`, `Device`, `Port`, `Date`, `Duration` |
| `DeviceLog` (`GetInfo` / `GetDeviceLog`) | Plain text lines | Format: `DD.MM.YY HH:MM:SS <message>`. Categorized into `internet`, `wifi`, `telephony`, `usb`, or `system` via prefix/keyword matching. |

---

## 4. Authentication Protocol (`login_sid.lua?version=2`)

1. **Request Challenge:**
   ```http
   GET /login_sid.lua?version=2 HTTP/1.1
   Host: <FRITZ_HOST>
   ```
   Returns XML:
   ```xml
   <SessionInfo>
     <SID>0000000000000000</SID>
     <Challenge>2$60000$<hex-salt1>$6000$<hex-salt2></Challenge>
     <BlockTime>0</BlockTime>
     <Rights/>
   </SessionInfo>
   ```
   If `BlockTime > 0`, abort immediately and report the cooldown duration to the caller.

2. **Compute Challenge Response:**
   - **v2 (PBKDF2-HMAC-SHA256, `Challenge` starts with `2$`):**
     Split `2$iter1$salt1$iter2$salt2` (`salt1` and `salt2` are hex-encoded byte slices):
     ```text
     hash1    = PBKDF2-HMAC-SHA256(password_bytes, salt1_bytes, iter1, 32)  // raw 32 bytes
     hash2    = PBKDF2-HMAC-SHA256(hash1,          salt2_bytes, iter2, 32)  // raw 32 bytes
     response = hex(salt2_bytes) + "$" + hex(hash2)
     ```
   - **v1 fallback (legacy FRITZ!OS):**
     ```text
     utf16le  = encodeUTF16LE("<challenge>-<password>")
     response = "<challenge>-" + hex(MD5(utf16le))
     ```

3. **Submit Credentials:**
   ```http
   POST /login_sid.lua?version=2 HTTP/1.1
   Content-Type: application/x-www-form-urlencoded

   username=<urlenc>&response=<urlenc>
   ```
   Parse `<SID>` and `<Rights>` pairs (`<Name>` + `<Access>`). A valid login returns a non-zero 16-hex-character SID (anything other than `0000000000000000`).

4. **Immediate Logout (Interactive Logins):**
   Immediately invalidate the temporary SID so login checks never leak router sessions:
   ```http
   GET /login_sid.lua?version=2&logout=1&sid=<sid> HTTP/1.1
   ```

---

## 5. Optional Read-Only `data.lua?page=ecoStat` Specification

When `FRITZ_ENABLE_WEBUI_METRICS=true`, the collector fetches router CPU utilization, CPU temperature, and RAM breakdown using a single reused WebUI SID:

```http
POST /data.lua HTTP/1.1
Content-Type: application/x-www-form-urlencoded

xhr=1&sid=<sid>&page=ecoStat
```

- **Defensive Parsing (FRITZ!OS 7.x / 8.x):** Extract `data.cpuutil`, `data.cputemp`, and `data.ramusage` (split across strict/active, cache, and free percentages). Structures differ slightly between FRITZ!OS releases and router models; missing fields map to `null` rather than failing the poll.
- **Sample Ordering:** Time-series arrays report the **newest sample at index `0`**.
- **Fallback:** If disabled (`FRITZ_ENABLE_WEBUI_METRICS=false`), unauthorized, or absent on a given firmware build, skip gracefully without degrading other collector tiers.

---

## 6. Critical FRITZ!Box Gotchas

1. **`X_AVM-DE_GetOnlineMonitor` comma-separated byte/s arrays:**
   `Newds_current_bps`, `Newus_current_bps`, `Newmc_current_bps`, `Newprio_realtime_bps`, `Newprio_high_bps`, `Newprio_default_bps`, and `Newprio_low_bps` return **comma-separated strings** (e.g. `"384928,450139,..."`) representing **bytes per second** — despite the `_bps` suffix! **Index `0`** is the newest sample. Always split on `,` and parse index `0` (never pass the raw string directly to `strconv.ParseInt`). Multiply by `8` for bits/s, or `(bytesPerSec * 8) / 1_000_000` for Mbit/s.

2. **`WANDSLInterfaceConfig:1` `0.1 dB` integer scaling:**
   Noise margin (SNR), attenuation, and transmit power integers are scaled by `10`. Divide by `10.0` to obtain real `dB` / `dBm` values.

3. **`WANPPPConnection:1` vs. `WANIPConnection:1` & non-DSL routers:**
   Prefer `WANPPPConnection:1` when `ConnectionStatus == "Connected"`; fall back to `WANIPConnection:1` for Fiber, Cable, DHCP, or IP-Client setups. Probe `WANDSLInterfaceConfig:1` gracefully and skip when absent.

4. **HTTP Digest Auth variants on `:49443`:**
   Different FRITZ!OS versions vary Digest challenges. The client must support both `MD5` and `SHA-256`, both `qop="auth"` and omitted `qop`, quoted parameter values, `opaque`, nonce reuse with incrementing `nc`, and a single automatic `401` retry.

5. **Low concurrent WebUI SID limit (~10–20 sessions):**
   Interactive dashboard logins must always call `logout=1&sid=<sid>` immediately after checking rights. The optional `ecoStat` enricher must reuse a single SID (re-authenticating only on expiry) and explicitly log it out during graceful shutdown.

6. **`ISO-8859-1` XML encodings:**
   `DeviceLog`, `CallList`, and `HostList` responses may declare `ISO-8859-1`, `latin1`, or `windows-1252`. Register a custom `CharsetReader` on `encoding/xml.Decoder` so non-UTF-8 characters (such as umlauts in hostnames or phonebook entries) decode cleanly.

7. **`X_AVM-DE_Homeauto:1` SOAP fault `713`:**
   Error code `713` (`SpecifiedArrayIndexInvalid`) indicates either zero Smart Home devices (when returned at `NewIndex=0`) or the normal end of the list (when returned at `NewIndex=i > 0`). Treat it as clean loop termination, not a collector failure.

8. **Mixed IPv4/IPv6 values, DS-Lite, and control URL quirks in WAN/IGD2 responses:**
   On dual-stack, DS-Lite, or IPv6-dominant FRITZ!Box setups, `WANPPPConnection:1#GetInfo` / `WANIPConnection:1#GetInfo` may return IPv6 addresses inside `NewDNSServers` (or even `NewExternalIPAddress`), or omit the IPv4 address entirely when DS-Lite/PCP is active. Try `/igd2upnp/control/WANIPConn2` first and fall back to `/igd2upnp/control/WANIPConn1` for `WANIPConnection:2` actions (`GetExternalIPAddress`, IPv6 address/prefix, DNS servers). Always parse and partition external IPs, gateways, and DNS servers strictly by IP family (`netip.ParseAddr`, `Unmap()`, rejecting `0.0.0.0` / `::`).

9. **IGD vs. TR-064 `GetAddonInfos`, DS-Lite status, and `GetFirewallStatus` element names:**
   IPv4 DNS fallback (`NewDNSServer1`, `NewDNSServer2`) and `NewX_AVM_DE_WANAccessType` are returned by the **IGD** `WANCommonInterfaceConfig:1#GetAddonInfos` action (`/igd2upnp/control/WANCommonIFC1` with fallback to `/igdupnp/control/WANCommonIFC1`), not by the TR-064 `X_AVM-DE_GetAddonInfos` action. Query DS-Lite state via `X_AVM_DE_GetDsliteStatus` (`NewX_AVM_DE_DsliteStatus`) on the same IGD endpoint. On `WANIPv6FirewallControl:1#GetFirewallStatus`, some FRITZ!OS releases omit the `New` prefix and emit `<FirewallEnabled>` and `<InboundPinholeAllowed>` directly; check the unprefixed names first and fall back to `NewFirewallEnabled` / `NewInboundPinholeAllowed`.

10. **Control URL aliases for `UserInterface:1` and `LANEthernetInterfaceConfig:1`:**
    Standard FRITZ!OS releases expose `UserInterface:1` at `/upnp/control/userif` (older docs list `/upnp/control/userinterface`) and `LANEthernetInterfaceConfig:1` at `/upnp/control/lanethernetifcfg` (older docs list `/upnp/control/lanethernetifconfig`). Prefer the canonical short paths and fall back to the long aliases on error. Decouple `LANHostConfigManagement:1#GetInfo` from Ethernet polling so DHCP settings remain available even when `LANEthernetInterfaceConfig:1` fails.
