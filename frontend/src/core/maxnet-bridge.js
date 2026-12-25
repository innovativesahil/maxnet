/* ==============================================================================
   OpenWrt CONTROLLER WINDOW BRIDGE
   Exposes all verified controller functions to global window for HTML event handlers
   ============================================================================== */
import {
  submitLogin,
  logoutSession,
  hideLogoutConfirm,
  switchTab,
  toggleTheme,
  setThemeMode,
  toggleSettingsMenu,
  toggleNotificationCenter,
  toggleCyberGlow,
  toggleDenseMode,
  toggleLiteMode,
  toggleHapticFeedback,
  toggleAutoRefresh,
  openSettingModal,
  closeSettingModal,
  saveSettingModal,
  openSettingPage,
  handleSettingsBack,
  filterSettingsSearch,
  clearSettingsSearch,
  toggleAccordion,
  onModalOverlayClick,
  resetTopologyZoom,
  fitTopologyToScreen,
  zoomTopology,
  closeTopoNodeDetail,
  openTopoNodeClientPage,
  openTopoNodeSettings,
  closeTopoJsonModal,
  copyTopoJsonToClipboard,
  applyImportedTopoJson,
  openExportTopologyModal,
  openImportTopologyModal,
  closeTopoEvidenceModal,
  resetTopologyLayersConfig,
  autoMapNetworkTopology,
  syncRealClientsToTopology,
  toggleAnimFlow,
  switchAdbSubView,
  fetchAdbSmsPage,
  filterAdbSmsPage,
  closeAdbSmsModal,
  fetchAdbCallsPage,
  filterAdbCallsPage,
  closeAdbCallLogsModal,
  fetchAdbContactsPage,
  filterAdbContactsPage,
  closeAdbContactsModal,
  captureAdbScreenshot,
  closeAdbScreenshotModal,
  runDeviceWake,
  runDeviceSleep,
  runDeviceReboot,
  runDeviceAirplane,
  togglePhoneTorch,
  volumePhone,
  enableWirelessAdb,
  toggleAdbUsbTethering,
  loadUsbVbusStatus,
  toggleUsbVbusPower,
  copyAdbSerial,
  openImportAdbKeysModal,
  closeImportAdbKeysModal,
  exportAdbKeys,
  handleAdbKeyFileUpload,
  toggleSelectAllAdbDevices,
  submitImportAdbKeys,
  saveUsbWanConfig,
  restartNetworkAndMultilink,
  scheduleNetworkAutoSave,
  saveSecurityPolicy,
  saveWanInterfaceConfig,
  loadWanInterfaceConfig,
  toggleDhcpControls,
  toggleIpv6Master,
  saveWebhooksConfig,
  testWebhookProvider,
  loadPppoeConfig,
  togglePppoeClient,
  togglePppoeServer,
  toggleSmbService,
  copySmbPath,
  saveSmbCredentials,
  resetSmbDefaultPassword,
  toggleDufsService,
  openDufsPortal,
  onDufsPathModalChange,
  selectDufsPathPreset,
  toggleDufsQrCreds,
  setDufsReadOnly,
  resetDufsDefaultAuth,
  disableDufsAuth,
  copyModalSecretValue,
  toggleModalSecretVisibility,
  toggleStorageExpandPanel,
  toggleSecretInputEye,
  onDufsPathExpandOpen,
  onDufsPathInlineChange,
  selectDufsPathInlinePreset,
  saveInlineDufsPath,
  onDufsPermCheckboxChange,
  onDufsCredsExpandOpen,
  saveInlineDufsAuth,
  copyDufsPassword,
  copyDufsQuickLoginUrl,
  copyDufsUrlWithCreds,
  onSmbCredsExpandOpen,
  copySmbPassword,
  toggleTailscaleService,
  startTailscaleWebLogin,
  logoutTailscale,
  restartTailscale,
  applyTailscalePrefs,
  selectTsSubnetPrefixPreset,
  onTsCustomRoutesInput,
  selectTsExitNodeChoice,
  selectTsNetfilterChoice,
  selectTsAddRoutePrefix,
  onTsAddRouteInput,
  quickSwitchTsPrefix,
  removeTsCustomRoute,
  runTailscaleNetcheck,
  copyTsAuthUrl,
  switchDiagTool,
  toggleDiagExecution,
  stopDiagExecution,
  generateSupportReport,
  downloadActiveSupportReport,
  shareActiveSupportReport,
  discardActiveSupportReport,
  toggleDiagRawLog,
  clearDiagResults,
  setPortScanMode,
  setDnsQueryType,
  confirmRebootRouter,
  showFactoryResetModal,
  closeFactoryResetModal,
  openFirmwareFlashModal,
  closeFirmwareFlashModal,
  openRamBootModal,
  closeRamBootModal,
  executeDirectRamBoot,
  startFirmwareFlash,
  executeFactoryReset,
  downloadBackupArchive,
  handleRestoreFileChosen,
  uploadRestoreArchive,
  clearDnsAndConntrack,
  toggleAutoUpdate,
  toggleBetaTesterChannel,
  closeBetaWarningModal,
  confirmBetaTesterEnable,
  checkLatestFirmwareUpdate,
  onManualFirmwareSelected,
  clearSelectedFirmwareFile,
  openManualFlashModal,
  executeManualUploadAndFlash,
  switchLogType,
  refreshLogViewer,
  downloadActiveLog,
  switchPackageTab,
  switchPkgCategoryFilter,
  quickSearchPackage,
  switchDiscoveredFilter,
  onSearchServices,
  clearServiceSearch,
  openServiceSortModal,
  setServiceSortMode,
  openServiceDetail,
  closeServiceDetail,
  toggleServicesLivePoll,
  controlDiscoveredService,
  installPackage,
  upgradePackage,
  uninstallPackage,
  handlePackageSearchInput,
  clearPackageSearch,
  openPackageDetailModal,
  openPkgSubView,
  closePkgSubView,
  syncPkgViewFromHash,
  onSearchInstalledPackages,
  clearInstalledPkgSearch,
  runInlinePkgUpdate,
  runInlinePkgUpgrade,
  toggleDhcpIndicatorTooltip,
  closeDhcpIndicatorTooltip,
  updatePackageRepositories,
  closeSslHelpModal,
  onSearchClients,
  clearDhcpClientSearch,
  setClientSort,
  setDhcpFilterMode,
  openDhcpSortModal,
  showToast,
  apiFetch,
  fetchDeviceInfo,
  fetchTailscale,
  fetchAdbLiveTelemetry,
  fetchWifiConfig,
  fetchWifiClients,
  setWifiApFilter,
  wifiClientAction,
  renderWifiClients,
  loadSystemSettings,
  toggleSystemTimezoneMenu,
  filterSystemTimezoneOptions,
  selectSystemTimezone,
  applyCustomSystemTimezone,
  saveSystemSettingsPage,
  toggleScheduledAutoReboot,
  saveScheduledAutoRebootTime,
  saveWifiSettings,
  onToggleHe160,
  switchChannelAndEnableHe160,
  refreshWifi5DiagModal,
  scanNearbyWifi,
  connectToWifiNetwork,
  disconnectWifiWan,
  toggleWifiMasterPower,
  togglePasswordVisibility,
  fetchRepeaterStatus,
  toggleRepeaterEnabled,
  scanRepeaterWifi,
  openRepeaterConnectModal,
  closeRepeaterConnectModal,
  setRepeaterProto,
  toggleRepeaterAdvanced,
  openRepeaterHiddenNetworkModal,
  updateRepeaterManualSecurity,
  submitRepeaterConnect,
  disconnectRepeaterWifi,
  retryLastRepeaterConnect,
  refreshOperationModeBadge,
  loadOperationModePage,
  loadMeshNetworkPage,
  setApListSearch,
  setApListFilter,
  loadMoreApListNodes,
  renderOpModeApLists,
  drawMeshNodeIcon,
  selectRouterRole,
  stageRouterRole,
  confirmStagedRouterRole,
  toggleRepeaterScannerPanel,
  setOpModeLanDraftMode,
  onOpModeLanInput,
  discardOpModeLanDraft,
  saveOpModeLanDraft,
  toggleOpModeRoleSelector,
  setOpModeRoleSelectorExpanded,
  applyRoleRestrictions,
  renderRoleConfigPanel,
  toggleRoleRoaming,
  triggerMeshJoinNow,
  updateBridgeVlanSetting,
  toggleBridgeStp,
  toggleBridgeVlanFiltering,
  getRoleDisplayLabel,
  getDisabledPagesForRole,
  refreshOpModeDiscovery,
  openOpModeSwitchModal,
  closeOpModeSwitchModal,
  openOpModeRepeaterAction,
  setModalApIpType,
  setOpModeApIpType,
  submitOpModeSwitch,
  setLocalApIpType,
  applyLocalApIpSettings,
  toggleMainAutoSyncWifi,
  resyncMeshAps,
  openApRemoteConfigModal,
  closeApRemoteConfigModal,
  toggleApRemoteWifiOverride,
  toggleRemCustomWifi,
  saveRemoteApWifiPatch,
  saveRemoteApSystemPatch,
  setModalRemNodeIpType,
  copyMainWifiToRemoteModal,
  saveRemoteApWifi,
  saveRemoteApSystem,
  syncMainWifiToSingleAp,
  rebootRemoteAp,
  switchRemoteApToRouterMode,
  removeOfflineAp,
  fetchHwGesturesConfig,
  toggleHwLedAuto,
  openDhcpHistoryModal,
  closeDhcpHistoryModal,
  clearDhcpHistoryLedger,
  clearAllNotifications,
  deleteNotification,
  loadNotificationsPage,
  confirmOpenPortUrl,
  sendTerminalKey,
  initWebUiSettingsPage,
  toggleNotificationTrigger,
  loadNotificationTriggers,
  openNotificationSettingsModal,
  closeNotificationSettingsModal
} from './maxnet-engine.js';

// Helper aliases and inline handler adapters
function filterAdbSms(val) {
  if (typeof filterAdbSmsPage === 'function') filterAdbSmsPage(val);
}

function filterAdbContacts(val) {
  if (typeof filterAdbContactsPage === 'function') filterAdbContactsPage(val);
}

function showNotificationToast(msg, isError) {
  if (typeof showToast === 'function') showToast(msg, isError ? 'error' : 'info');
}

function saveSmbGuestSetting(checked) {
  if (typeof saveSettingModal === 'function') saveSettingModal();
}

async function powerCycleUsbHub() {
  if (typeof showToast === 'function') showToast('Power cycling USB hub (VBUS reset)...', 'warning');
  try {
    const res = await apiFetch('/cgi-bin/usb_wan?action=power_cycle', { method: 'POST' });
    const data = await res.json().catch(() => ({}));
    if (data && data.status === 'ok') {
      if (typeof loadUsbVbusStatus === 'function') loadUsbVbusStatus();
      if (typeof showToast === 'function') showToast(data.message || 'USB Hub power cycled successfully!', 'success');
    } else {
      if (typeof showToast === 'function') showToast((data && data.message) || 'USB power cycle failed', 'error');
    }
  } catch (e) {
    if (typeof showToast === 'function') showToast('USB power cycle failed: ' + (e.message || 'error'), 'error');
  }
}

if (typeof window !== 'undefined') {
  // Global token injection for all CGI requests
  if (window.fetch) {
    const rawFetch = window.fetch;
    window.fetch = function(input, init) {
      let opts = init || {};
      const token = localStorage.getItem('maxnet_token');
      if (token && typeof input === 'string' && input.includes('/cgi-bin/')) {
        const headers = new Headers(opts.headers || {});
        if (!headers.has('Authorization')) {
          headers.set('Authorization', 'Bearer ' + token);
        }
        if (!headers.has('X-Session-Token')) {
          headers.set('X-Session-Token', token);
        }
        opts = { ...opts, headers };
      }
      return rawFetch.call(this, input, opts);
    };
  }

  // Explicit window property assignments for high performance & legacy compatibility
  window.submitLogin = submitLogin;
  window.logoutSession = logoutSession;
  window.hideLogoutConfirm = hideLogoutConfirm;
  window.switchTab = switchTab;
  window.toggleTheme = toggleTheme;
  window.setThemeMode = setThemeMode;
  window.toggleSettingsMenu = toggleSettingsMenu;
  window.toggleNotificationCenter = toggleNotificationCenter;
  window.toggleCyberGlow = toggleCyberGlow;
  window.toggleDenseMode = toggleDenseMode;
  window.toggleLiteMode = toggleLiteMode;
  window.toggleHapticFeedback = toggleHapticFeedback;
  window.toggleAutoRefresh = toggleAutoRefresh;
  window.openSettingModal = openSettingModal;
  window.closeSettingModal = closeSettingModal;
  window.saveSettingModal = saveSettingModal;
  window.openSettingPage = openSettingPage;
  window.handleSettingsBack = handleSettingsBack;
  window.filterSettingsSearch = filterSettingsSearch;
  window.clearSettingsSearch = clearSettingsSearch;
  window.toggleAccordion = toggleAccordion;
  window.onModalOverlayClick = onModalOverlayClick;
  window.resetTopologyZoom = resetTopologyZoom;
  window.fitTopologyToScreen = fitTopologyToScreen;
  window.zoomTopology = zoomTopology;
  window.closeTopoNodeDetail = closeTopoNodeDetail;
  window.openTopoNodeClientPage = openTopoNodeClientPage;
  window.openTopoNodeSettings = openTopoNodeSettings;
  window.closeTopoJsonModal = closeTopoJsonModal;
  window.copyTopoJsonToClipboard = copyTopoJsonToClipboard;
  window.applyImportedTopoJson = applyImportedTopoJson;
  window.openExportTopologyModal = openExportTopologyModal;
  window.openImportTopologyModal = openImportTopologyModal;
  window.closeTopoEvidenceModal = closeTopoEvidenceModal;
  window.resetTopologyLayersConfig = resetTopologyLayersConfig;
  window.autoMapNetworkTopology = autoMapNetworkTopology;
  window.toggleAnimFlow = toggleAnimFlow;
  window.switchAdbSubView = switchAdbSubView;
  window.fetchAdbSmsPage = fetchAdbSmsPage;
  window.filterAdbSmsPage = filterAdbSmsPage;
  window.closeAdbSmsModal = closeAdbSmsModal;
  window.fetchAdbCallsPage = fetchAdbCallsPage;
  window.filterAdbCallsPage = filterAdbCallsPage;
  window.closeAdbCallLogsModal = closeAdbCallLogsModal;
  window.fetchAdbContactsPage = fetchAdbContactsPage;
  window.filterAdbContactsPage = filterAdbContactsPage;
  window.closeAdbContactsModal = closeAdbContactsModal;
  window.captureAdbScreenshot = captureAdbScreenshot;
  window.closeAdbScreenshotModal = closeAdbScreenshotModal;
  window.runDeviceWake = runDeviceWake;
  window.runDeviceSleep = runDeviceSleep;
  window.runDeviceReboot = runDeviceReboot;
  window.runDeviceAirplane = runDeviceAirplane;
  window.togglePhoneTorch = togglePhoneTorch;
  window.volumePhone = volumePhone;
  window.enableWirelessAdb = enableWirelessAdb;
  window.copyAdbSerial = copyAdbSerial;
  window.openImportAdbKeysModal = openImportAdbKeysModal;
  window.closeImportAdbKeysModal = closeImportAdbKeysModal;
  window.exportAdbKeys = exportAdbKeys;
  window.handleAdbKeyFileUpload = handleAdbKeyFileUpload;
  window.toggleSelectAllAdbDevices = toggleSelectAllAdbDevices;
  window.submitImportAdbKeys = submitImportAdbKeys;
  window.saveUsbWanConfig = saveUsbWanConfig;
  window.restartNetworkAndMultilink = restartNetworkAndMultilink;
  window.scheduleNetworkAutoSave = scheduleNetworkAutoSave;
  window.saveSecurityPolicy = saveSecurityPolicy;
  window.saveWanInterfaceConfig = saveWanInterfaceConfig;
  window.loadWanInterfaceConfig = loadWanInterfaceConfig;
  window.toggleDhcpControls = toggleDhcpControls;
  window.toggleIpv6Master = toggleIpv6Master;
  window.saveWebhooksConfig = saveWebhooksConfig;
  window.testWebhookProvider = testWebhookProvider;
  window.loadPppoeConfig = loadPppoeConfig;
  window.togglePppoeClient = togglePppoeClient;
  window.togglePppoeServer = togglePppoeServer;
  window.toggleSmbService = toggleSmbService;
  window.copySmbPath = copySmbPath;
  window.saveSmbCredentials = saveSmbCredentials;
  window.resetSmbDefaultPassword = resetSmbDefaultPassword;
  window.toggleDufsService = toggleDufsService;
  window.openDufsPortal = openDufsPortal;
  window.onDufsPathModalChange = onDufsPathModalChange;
  window.selectDufsPathPreset = selectDufsPathPreset;
  window.toggleDufsQrCreds = toggleDufsQrCreds;
  window.setDufsReadOnly = setDufsReadOnly;
  window.resetDufsDefaultAuth = resetDufsDefaultAuth;
  window.disableDufsAuth = disableDufsAuth;
  window.copyModalSecretValue = copyModalSecretValue;
  window.toggleModalSecretVisibility = toggleModalSecretVisibility;
  window.toggleStorageExpandPanel = toggleStorageExpandPanel;
  window.toggleSecretInputEye = toggleSecretInputEye;
  window.onDufsPathExpandOpen = onDufsPathExpandOpen;
  window.onDufsPathInlineChange = onDufsPathInlineChange;
  window.selectDufsPathInlinePreset = selectDufsPathInlinePreset;
  window.saveInlineDufsPath = saveInlineDufsPath;
  window.onDufsPermCheckboxChange = onDufsPermCheckboxChange;
  window.onDufsCredsExpandOpen = onDufsCredsExpandOpen;
  window.saveInlineDufsAuth = saveInlineDufsAuth;
  window.copyDufsPassword = copyDufsPassword;
  window.copyDufsQuickLoginUrl = copyDufsQuickLoginUrl;
  window.copyDufsUrlWithCreds = copyDufsUrlWithCreds;
  window.onSmbCredsExpandOpen = onSmbCredsExpandOpen;
  window.copySmbPassword = copySmbPassword;
  window.toggleTailscaleService = toggleTailscaleService;
  window.startTailscaleWebLogin = startTailscaleWebLogin;
  window.logoutTailscale = logoutTailscale;
  window.restartTailscale = restartTailscale;
  window.applyTailscalePrefs = applyTailscalePrefs;
  window.selectTsSubnetPrefixPreset = selectTsSubnetPrefixPreset;
  window.onTsCustomRoutesInput = onTsCustomRoutesInput;
  window.selectTsExitNodeChoice = selectTsExitNodeChoice;
  window.selectTsNetfilterChoice = selectTsNetfilterChoice;
  window.selectTsAddRoutePrefix = selectTsAddRoutePrefix;
  window.onTsAddRouteInput = onTsAddRouteInput;
  window.quickSwitchTsPrefix = quickSwitchTsPrefix;
  window.removeTsCustomRoute = removeTsCustomRoute;
  window.runTailscaleNetcheck = runTailscaleNetcheck;
  window.copyTsAuthUrl = copyTsAuthUrl;
  window.switchDiagTool = switchDiagTool;
  window.toggleDiagExecution = toggleDiagExecution;
  window.stopDiagExecution = stopDiagExecution;
  window.generateSupportReport = generateSupportReport;
  window.downloadActiveSupportReport = downloadActiveSupportReport;
  window.shareActiveSupportReport = shareActiveSupportReport;
  window.discardActiveSupportReport = discardActiveSupportReport;
  window.toggleDiagRawLog = toggleDiagRawLog;
  window.clearDiagResults = clearDiagResults;
  window.setPortScanMode = setPortScanMode;
  window.setDnsQueryType = setDnsQueryType;
  window.confirmRebootRouter = confirmRebootRouter;
  window.showFactoryResetModal = showFactoryResetModal;
  window.closeFactoryResetModal = closeFactoryResetModal;
  window.openFirmwareFlashModal = openFirmwareFlashModal;
  window.closeFirmwareFlashModal = closeFirmwareFlashModal;
  window.openRamBootModal = openRamBootModal;
  window.closeRamBootModal = closeRamBootModal;
  window.executeDirectRamBoot = executeDirectRamBoot;
  window.startFirmwareFlash = startFirmwareFlash;
  window.executeFactoryReset = executeFactoryReset;
  window.downloadBackupArchive = downloadBackupArchive;
  window.handleRestoreFileChosen = handleRestoreFileChosen;
  window.uploadRestoreArchive = uploadRestoreArchive;
  window.clearDnsAndConntrack = clearDnsAndConntrack;
  window.toggleAutoUpdate = toggleAutoUpdate;
  window.checkLatestFirmwareUpdate = checkLatestFirmwareUpdate;
  window.switchLogType = switchLogType;
  window.refreshLogViewer = refreshLogViewer;
  window.downloadActiveLog = downloadActiveLog;
  window.switchPackageTab = switchPackageTab;
  window.switchPkgCategoryFilter = switchPkgCategoryFilter;
  window.quickSearchPackage = quickSearchPackage;
  window.switchDiscoveredFilter = switchDiscoveredFilter;
  window.onSearchServices = onSearchServices;
  window.clearServiceSearch = clearServiceSearch;
  window.openServiceSortModal = openServiceSortModal;
  window.setServiceSortMode = setServiceSortMode;
  window.openServiceDetail = openServiceDetail;
  window.closeServiceDetail = closeServiceDetail;
  window.toggleServicesLivePoll = toggleServicesLivePoll;
  window.controlDiscoveredService = controlDiscoveredService;
  window.installPackage = installPackage;
  window.upgradePackage = upgradePackage;
  window.uninstallPackage = uninstallPackage;
  window.handlePackageSearchInput = handlePackageSearchInput;
  window.clearPackageSearch = clearPackageSearch;
  window.openPackageDetailModal = openPackageDetailModal;
  window.openPkgSubView = openPkgSubView;
  window.closePkgSubView = closePkgSubView;
  window.syncPkgViewFromHash = syncPkgViewFromHash;
  window.onSearchInstalledPackages = onSearchInstalledPackages;
  window.clearInstalledPkgSearch = clearInstalledPkgSearch;
  window.runInlinePkgUpdate = runInlinePkgUpdate;
  window.runInlinePkgUpgrade = runInlinePkgUpgrade;
  window.toggleDhcpIndicatorTooltip = toggleDhcpIndicatorTooltip;
  window.closeDhcpIndicatorTooltip = closeDhcpIndicatorTooltip;
  window.updatePackageRepositories = updatePackageRepositories;
  window.closeSslHelpModal = closeSslHelpModal;
  window.onSearchClients = onSearchClients;
  window.clearDhcpClientSearch = clearDhcpClientSearch;
  window.setClientSort = setClientSort;
  window.setDhcpFilterMode = setDhcpFilterMode;
  window.openDhcpSortModal = openDhcpSortModal;
  window.showToast = showToast;
  window.apiFetch = apiFetch;
  window.fetchDeviceInfo = fetchDeviceInfo;
  window.fetchTailscale = fetchTailscale;
  window.fetchAdbLiveTelemetry = fetchAdbLiveTelemetry;
  window.filterAdbSms = filterAdbSms;
  window.filterAdbContacts = filterAdbContacts;
  window.showNotificationToast = showNotificationToast;
  window.saveSmbGuestSetting = saveSmbGuestSetting;
  window.powerCycleUsbHub = powerCycleUsbHub;
  window.toggleAdbUsbTethering = toggleAdbUsbTethering;
  window.loadUsbVbusStatus = loadUsbVbusStatus;
  window.toggleUsbVbusPower = toggleUsbVbusPower;
  window.fetchWifiConfig = fetchWifiConfig;
  window.fetchWifiClients = fetchWifiClients;
  window.setWifiApFilter = setWifiApFilter;
  window.wifiClientAction = wifiClientAction;
  window.renderWifiClients = renderWifiClients;
  window.loadSystemSettings = loadSystemSettings;
  window.toggleSystemTimezoneMenu = toggleSystemTimezoneMenu;
  window.filterSystemTimezoneOptions = filterSystemTimezoneOptions;
  window.selectSystemTimezone = selectSystemTimezone;
  window.applyCustomSystemTimezone = applyCustomSystemTimezone;
  window.saveSystemSettingsPage = saveSystemSettingsPage;
  window.toggleScheduledAutoReboot = toggleScheduledAutoReboot;
  window.saveScheduledAutoRebootTime = saveScheduledAutoRebootTime;
  window.saveWifiSettings = saveWifiSettings;
  window.onToggleHe160 = onToggleHe160;
  window.switchChannelAndEnableHe160 = switchChannelAndEnableHe160;
  window.refreshWifi5DiagModal = refreshWifi5DiagModal;
  window.scanNearbyWifi = scanNearbyWifi;
  window.connectToWifiNetwork = connectToWifiNetwork;
  window.disconnectWifiWan = disconnectWifiWan;
  window.toggleWifiMasterPower = toggleWifiMasterPower;
  window.togglePasswordVisibility = togglePasswordVisibility;
  window.fetchRepeaterStatus = fetchRepeaterStatus;
  window.toggleRepeaterEnabled = toggleRepeaterEnabled;
  window.scanRepeaterWifi = scanRepeaterWifi;
  window.openRepeaterConnectModal = openRepeaterConnectModal;
  window.closeRepeaterConnectModal = closeRepeaterConnectModal;
  window.setRepeaterProto = setRepeaterProto;
  window.toggleRepeaterAdvanced = toggleRepeaterAdvanced;
  window.openRepeaterHiddenNetworkModal = openRepeaterHiddenNetworkModal;
  window.updateRepeaterManualSecurity = updateRepeaterManualSecurity;
  window.submitRepeaterConnect = submitRepeaterConnect;
  window.disconnectRepeaterWifi = disconnectRepeaterWifi;
  window.retryLastRepeaterConnect = retryLastRepeaterConnect;
  window.refreshOperationModeBadge = refreshOperationModeBadge;
  window.loadOperationModePage = loadOperationModePage;
  window.loadMeshNetworkPage = loadMeshNetworkPage;
  window.setApListSearch = setApListSearch;
  window.setApListFilter = setApListFilter;
  window.loadMoreApListNodes = loadMoreApListNodes;
  window.renderOpModeApLists = renderOpModeApLists;
  window.drawMeshNodeIcon = drawMeshNodeIcon;
  window.selectRouterRole = selectRouterRole;
  window.stageRouterRole = stageRouterRole;
  window.confirmStagedRouterRole = confirmStagedRouterRole;
  window.toggleRepeaterScannerPanel = toggleRepeaterScannerPanel;
  window.setOpModeLanDraftMode = setOpModeLanDraftMode;
  window.onOpModeLanInput = onOpModeLanInput;
  window.discardOpModeLanDraft = discardOpModeLanDraft;
  window.saveOpModeLanDraft = saveOpModeLanDraft;
  window.toggleOpModeRoleSelector = toggleOpModeRoleSelector;
  window.setOpModeRoleSelectorExpanded = setOpModeRoleSelectorExpanded;
  window.applyRoleRestrictions = applyRoleRestrictions;
  window.renderRoleConfigPanel = renderRoleConfigPanel;
  window.toggleRoleRoaming = toggleRoleRoaming;
  window.triggerMeshJoinNow = triggerMeshJoinNow;
  window.updateBridgeVlanSetting = updateBridgeVlanSetting;
  window.toggleBridgeStp = toggleBridgeStp;
  window.toggleBridgeVlanFiltering = toggleBridgeVlanFiltering;
  window.getRoleDisplayLabel = getRoleDisplayLabel;
  window.getDisabledPagesForRole = getDisabledPagesForRole;
  window.refreshOpModeDiscovery = refreshOpModeDiscovery;
  window.openOpModeSwitchModal = openOpModeSwitchModal;
  window.closeOpModeSwitchModal = closeOpModeSwitchModal;
  window.openOpModeRepeaterAction = openOpModeRepeaterAction;
  window.setModalApIpType = setModalApIpType;
  window.setOpModeApIpType = setOpModeApIpType;
  window.submitOpModeSwitch = submitOpModeSwitch;
  window.setLocalApIpType = setLocalApIpType;
  window.applyLocalApIpSettings = applyLocalApIpSettings;
  window.toggleMainAutoSyncWifi = toggleMainAutoSyncWifi;
  window.resyncMeshAps = resyncMeshAps;
  window.openApRemoteConfigModal = openApRemoteConfigModal;
  window.closeApRemoteConfigModal = closeApRemoteConfigModal;
  window.toggleApRemoteWifiOverride = toggleApRemoteWifiOverride;
  window.toggleRemCustomWifi = toggleRemCustomWifi;
  window.saveRemoteApWifiPatch = saveRemoteApWifiPatch;
  window.saveRemoteApSystemPatch = saveRemoteApSystemPatch;
  window.setModalRemNodeIpType = setModalRemNodeIpType;
  window.copyMainWifiToRemoteModal = copyMainWifiToRemoteModal;
  window.saveRemoteApWifi = saveRemoteApWifi;
  window.saveRemoteApSystem = saveRemoteApSystem;
  window.syncMainWifiToSingleAp = syncMainWifiToSingleAp;
  window.rebootRemoteAp = rebootRemoteAp;
  window.switchRemoteApToRouterMode = switchRemoteApToRouterMode;
  window.removeOfflineAp = removeOfflineAp;
  window.fetchHwGesturesConfig = fetchHwGesturesConfig;
  window.toggleHwLedAuto = toggleHwLedAuto;
  window.openDhcpHistoryModal = openDhcpHistoryModal;
  window.closeDhcpHistoryModal = closeDhcpHistoryModal;
  window.clearDhcpHistoryLedger = clearDhcpHistoryLedger;
  window.clearAllNotifications = clearAllNotifications;
  window.deleteNotification = deleteNotification;
  window.loadNotificationsPage = loadNotificationsPage;
  window.confirmOpenPortUrl = confirmOpenPortUrl;
  window.sendTerminalKey = sendTerminalKey;
  window.initWebUiSettingsPage = initWebUiSettingsPage;
  window.toggleNotificationTrigger = toggleNotificationTrigger;
  window.loadNotificationTriggers = loadNotificationTriggers;
  window.openNotificationSettingsModal = openNotificationSettingsModal;
  window.closeNotificationSettingsModal = closeNotificationSettingsModal;

  // Mass object assign
  Object.assign(window, {
    confirmOpenPortUrl,
    sendTerminalKey,
    initWebUiSettingsPage,
    toggleNotificationTrigger,
    loadNotificationTriggers,
    fetchRepeaterStatus,
    toggleRepeaterEnabled,
    scanRepeaterWifi,
    openRepeaterConnectModal,
    closeRepeaterConnectModal,
    openRepeaterHiddenNetworkModal,
    updateRepeaterManualSecurity,
    submitRepeaterConnect,
    disconnectRepeaterWifi,
    retryLastRepeaterConnect,
    refreshOperationModeBadge,
    loadOperationModePage,
    loadMeshNetworkPage,
    setApListSearch,
    setApListFilter,
    loadMoreApListNodes,
    renderOpModeApLists,
    drawMeshNodeIcon,
    selectRouterRole,
    stageRouterRole,
    confirmStagedRouterRole,
    toggleRepeaterScannerPanel,
    setOpModeLanDraftMode,
    onOpModeLanInput,
    discardOpModeLanDraft,
    saveOpModeLanDraft,
    toggleOpModeRoleSelector,
    setOpModeRoleSelectorExpanded,
    applyRoleRestrictions,
    renderRoleConfigPanel,
    toggleRoleRoaming,
    triggerMeshJoinNow,
    updateBridgeVlanSetting,
    toggleBridgeStp,
    toggleBridgeVlanFiltering,
    getRoleDisplayLabel,
    getDisabledPagesForRole,
    refreshOpModeDiscovery,
    openOpModeSwitchModal,
    closeOpModeSwitchModal,
    openOpModeRepeaterAction,
    setModalApIpType,
    setOpModeApIpType,
    submitOpModeSwitch,
    setLocalApIpType,
    applyLocalApIpSettings,
    toggleMainAutoSyncWifi,
    resyncMeshAps,
    openApRemoteConfigModal,
    closeApRemoteConfigModal,
    toggleApRemoteWifiOverride,
    toggleRemCustomWifi,
    saveRemoteApWifiPatch,
    saveRemoteApSystemPatch,
    setModalRemNodeIpType,
    copyMainWifiToRemoteModal,
    saveRemoteApWifi,
    saveRemoteApSystem,
    syncMainWifiToSingleAp,
    rebootRemoteAp,
    switchRemoteApToRouterMode,
    removeOfflineAp,
    fetchHwGesturesConfig,
    toggleHwLedAuto,
    openDhcpHistoryModal,
    closeDhcpHistoryModal,
    clearDhcpHistoryLedger,
    clearAllNotifications,
    deleteNotification,
    loadNotificationsPage,
    fetchWifiConfig,
    fetchWifiClients,
    setWifiApFilter,
    wifiClientAction,
    renderWifiClients,
    loadSystemSettings,
    toggleSystemTimezoneMenu,
    filterSystemTimezoneOptions,
    selectSystemTimezone,
    applyCustomSystemTimezone,
    saveSystemSettingsPage,
    toggleScheduledAutoReboot,
    saveScheduledAutoRebootTime,
    saveWifiSettings,
    onToggleHe160,
    switchChannelAndEnableHe160,
    refreshWifi5DiagModal,
    scanNearbyWifi,
    connectToWifiNetwork,
    disconnectWifiWan,
    toggleWifiMasterPower,
    togglePasswordVisibility,
    submitLogin,
    logoutSession,
    hideLogoutConfirm,
    switchTab,
    toggleTheme,
    setThemeMode,
    toggleSettingsMenu,
    toggleNotificationCenter,
    toggleCyberGlow,
    toggleDenseMode,
    toggleLiteMode,
    toggleHapticFeedback,
    toggleAutoRefresh,
    openSettingModal,
    closeSettingModal,
    saveSettingModal,
    openSettingPage,
    handleSettingsBack,
    filterSettingsSearch,
    clearSettingsSearch,
    toggleAccordion,
    onModalOverlayClick,
    resetTopologyZoom,
    fitTopologyToScreen,
    zoomTopology,
    closeTopoNodeDetail,
    openTopoNodeClientPage,
    openTopoNodeSettings,
    closeTopoJsonModal,
    copyTopoJsonToClipboard,
    applyImportedTopoJson,
    openExportTopologyModal,
    openImportTopologyModal,
    closeTopoEvidenceModal,
    resetTopologyLayersConfig,
    autoMapNetworkTopology,
    toggleAnimFlow,
    switchAdbSubView,
    fetchAdbSmsPage,
    filterAdbSmsPage,
    closeAdbSmsModal,
    fetchAdbCallsPage,
    filterAdbCallsPage,
    closeAdbCallLogsModal,
    fetchAdbContactsPage,
    filterAdbContactsPage,
    closeAdbContactsModal,
    captureAdbScreenshot,
    closeAdbScreenshotModal,
    runDeviceWake,
    runDeviceSleep,
    runDeviceReboot,
    runDeviceAirplane,
    togglePhoneTorch,
    volumePhone,
    enableWirelessAdb,
    copyAdbSerial,
    openImportAdbKeysModal,
    closeImportAdbKeysModal,
    exportAdbKeys,
    handleAdbKeyFileUpload,
    submitImportAdbKeys,
    saveUsbWanConfig,
    restartNetworkAndMultilink,
    scheduleNetworkAutoSave,
    saveSecurityPolicy,
    saveWanInterfaceConfig,
    loadWanInterfaceConfig,
    toggleDhcpControls,
    toggleIpv6Master,
    saveWebhooksConfig,
    testWebhookProvider,
    loadPppoeConfig,
    togglePppoeClient,
    togglePppoeServer,
    toggleSmbService,
    copySmbPath,
    saveSmbCredentials,
    resetSmbDefaultPassword,
    toggleDufsService,
    openDufsPortal,
    onDufsPathModalChange,
    selectDufsPathPreset,
    toggleDufsQrCreds,
    setDufsReadOnly,
    resetDufsDefaultAuth,
    disableDufsAuth,
    copyModalSecretValue,
    toggleModalSecretVisibility,
    toggleStorageExpandPanel,
    toggleSecretInputEye,
    onDufsPathExpandOpen,
    onDufsPathInlineChange,
    selectDufsPathInlinePreset,
    saveInlineDufsPath,
    onDufsPermCheckboxChange,
    onDufsCredsExpandOpen,
    saveInlineDufsAuth,
    copyDufsPassword,
    copyDufsQuickLoginUrl,
    copyDufsUrlWithCreds,
    onSmbCredsExpandOpen,
    copySmbPassword,
    toggleTailscaleService,
    startTailscaleWebLogin,
    logoutTailscale,
    restartTailscale,
    applyTailscalePrefs,
    selectTsSubnetPrefixPreset,
    onTsCustomRoutesInput,
    selectTsExitNodeChoice,
    selectTsNetfilterChoice,
    selectTsAddRoutePrefix,
    onTsAddRouteInput,
    quickSwitchTsPrefix,
    removeTsCustomRoute,
    runTailscaleNetcheck,
    copyTsAuthUrl,
    switchDiagTool,
    toggleDiagExecution,
    stopDiagExecution,
    generateSupportReport,
    downloadActiveSupportReport,
    shareActiveSupportReport,
    discardActiveSupportReport,
    toggleDiagRawLog,
    clearDiagResults,
    setPortScanMode,
    setDnsQueryType,
    confirmRebootRouter,
    showFactoryResetModal,
    closeFactoryResetModal,
    executeFactoryReset,
    downloadBackupArchive,
    handleRestoreFileChosen,
    uploadRestoreArchive,
    clearDnsAndConntrack,
    toggleAutoUpdate,
    checkLatestFirmwareUpdate,
    onManualFirmwareSelected,
    clearSelectedFirmwareFile,
    openManualFlashModal,
    executeManualUploadAndFlash,
    switchLogType,
    refreshLogViewer,
    downloadActiveLog,
    switchPackageTab,
    switchPkgCategoryFilter,
    quickSearchPackage,
    switchDiscoveredFilter,
    onSearchServices,
    clearServiceSearch,
    openServiceSortModal,
    setServiceSortMode,
    openServiceDetail,
    closeServiceDetail,
    toggleServicesLivePoll,
    controlDiscoveredService,
    installPackage,
    upgradePackage,
    uninstallPackage,
    handlePackageSearchInput,
    clearPackageSearch,
    openPackageDetailModal,
    openPkgSubView,
    closePkgSubView,
    syncPkgViewFromHash,
    onSearchInstalledPackages,
    clearInstalledPkgSearch,
    runInlinePkgUpdate,
    runInlinePkgUpgrade,
    toggleDhcpIndicatorTooltip,
    closeDhcpIndicatorTooltip,
    updatePackageRepositories,
    closeSslHelpModal,
    onSearchClients,
    clearDhcpClientSearch,
    setClientSort,
    setDhcpFilterMode,
    openDhcpSortModal,
    showToast,
    apiFetch,
    fetchDeviceInfo,
    fetchTailscale,
    fetchAdbLiveTelemetry,
    filterAdbSms,
    filterAdbContacts,
    showNotificationToast,
    saveSmbGuestSetting,
    powerCycleUsbHub,
    toggleAdbUsbTethering,
    loadUsbVbusStatus,
    toggleUsbVbusPower
  });
}

export {
  submitLogin,
  logoutSession,
  hideLogoutConfirm,
  switchTab,
  toggleTheme,
  setThemeMode,
  toggleSettingsMenu,
  toggleNotificationCenter,
  toggleCyberGlow,
  toggleDenseMode,
  toggleLiteMode,
  toggleHapticFeedback,
  toggleAutoRefresh,
  openSettingModal,
  closeSettingModal,
  saveSettingModal,
  openSettingPage,
  handleSettingsBack,
  filterSettingsSearch,
  clearSettingsSearch,
  toggleAccordion,
  onModalOverlayClick,
  resetTopologyZoom,
  fitTopologyToScreen,
  zoomTopology,
  closeTopoNodeDetail,
  openTopoNodeClientPage,
  openTopoNodeSettings,
  closeTopoJsonModal,
  copyTopoJsonToClipboard,
  applyImportedTopoJson,
  openExportTopologyModal,
  openImportTopologyModal,
  closeTopoEvidenceModal,
  resetTopologyLayersConfig,
  autoMapNetworkTopology,
  syncRealClientsToTopology,
  toggleAnimFlow,
  switchAdbSubView,
  fetchAdbSmsPage,
  filterAdbSmsPage,
  closeAdbSmsModal,
  fetchAdbCallsPage,
  filterAdbCallsPage,
  closeAdbCallLogsModal,
  fetchAdbContactsPage,
  filterAdbContactsPage,
  closeAdbContactsModal,
  captureAdbScreenshot,
  closeAdbScreenshotModal,
  runDeviceWake,
  runDeviceSleep,
  runDeviceReboot,
  runDeviceAirplane,
  togglePhoneTorch,
  volumePhone,
  enableWirelessAdb,
  toggleAdbUsbTethering,
  loadUsbVbusStatus,
  toggleUsbVbusPower,
  copyAdbSerial,
  openImportAdbKeysModal,
  closeImportAdbKeysModal,
  exportAdbKeys,
  handleAdbKeyFileUpload,
  toggleSelectAllAdbDevices,
  submitImportAdbKeys,
  saveUsbWanConfig,
  restartNetworkAndMultilink,
  scheduleNetworkAutoSave,
  saveSecurityPolicy,
  saveWanInterfaceConfig,
  loadWanInterfaceConfig,
  toggleDhcpControls,
  toggleIpv6Master,
  saveWebhooksConfig,
  testWebhookProvider,
  loadPppoeConfig,
  togglePppoeClient,
  togglePppoeServer,
  toggleSmbService,
  copySmbPath,
  saveSmbCredentials,
  resetSmbDefaultPassword,
  toggleDufsService,
  openDufsPortal,
  onDufsPathModalChange,
  selectDufsPathPreset,
  toggleDufsQrCreds,
  setDufsReadOnly,
  resetDufsDefaultAuth,
  disableDufsAuth,
  copyModalSecretValue,
  toggleModalSecretVisibility,
  toggleStorageExpandPanel,
  toggleSecretInputEye,
  onDufsPathExpandOpen,
  onDufsPathInlineChange,
  selectDufsPathInlinePreset,
  saveInlineDufsPath,
  onDufsPermCheckboxChange,
  onDufsCredsExpandOpen,
  saveInlineDufsAuth,
  copyDufsPassword,
  copyDufsQuickLoginUrl,
  copyDufsUrlWithCreds,
  onSmbCredsExpandOpen,
  copySmbPassword,
  toggleTailscaleService,
  startTailscaleWebLogin,
  logoutTailscale,
  restartTailscale,
  applyTailscalePrefs,
  selectTsSubnetPrefixPreset,
  onTsCustomRoutesInput,
  selectTsExitNodeChoice,
  selectTsNetfilterChoice,
  selectTsAddRoutePrefix,
  onTsAddRouteInput,
  quickSwitchTsPrefix,
  removeTsCustomRoute,
  runTailscaleNetcheck,
  copyTsAuthUrl,
  switchDiagTool,
  toggleDiagExecution,
  stopDiagExecution,
  generateSupportReport,
  downloadActiveSupportReport,
  shareActiveSupportReport,
  discardActiveSupportReport,
  toggleDiagRawLog,
  clearDiagResults,
  setPortScanMode,
  setDnsQueryType,
  confirmRebootRouter,
  showFactoryResetModal,
  closeFactoryResetModal,
  openFirmwareFlashModal,
  closeFirmwareFlashModal,
  openRamBootModal,
  closeRamBootModal,
  executeDirectRamBoot,
  startFirmwareFlash,
  executeFactoryReset,
  downloadBackupArchive,
  handleRestoreFileChosen,
  uploadRestoreArchive,
  clearDnsAndConntrack,
  toggleAutoUpdate,
  toggleBetaTesterChannel,
  closeBetaWarningModal,
  confirmBetaTesterEnable,
  checkLatestFirmwareUpdate,
  onManualFirmwareSelected,
  clearSelectedFirmwareFile,
  openManualFlashModal,
  executeManualUploadAndFlash,
  switchLogType,
  refreshLogViewer,
  downloadActiveLog,
  switchPackageTab,
  switchPkgCategoryFilter,
  quickSearchPackage,
  switchDiscoveredFilter,
  onSearchServices,
  clearServiceSearch,
  openServiceSortModal,
  setServiceSortMode,
  openServiceDetail,
  closeServiceDetail,
  toggleServicesLivePoll,
  controlDiscoveredService,
  installPackage,
  upgradePackage,
  uninstallPackage,
  handlePackageSearchInput,
  clearPackageSearch,
  openPackageDetailModal,
  openPkgSubView,
  closePkgSubView,
  syncPkgViewFromHash,
  onSearchInstalledPackages,
  clearInstalledPkgSearch,
  runInlinePkgUpdate,
  runInlinePkgUpgrade,
  toggleDhcpIndicatorTooltip,
  closeDhcpIndicatorTooltip,
  updatePackageRepositories,
  closeSslHelpModal,
  onSearchClients,
  clearDhcpClientSearch,
  setClientSort,
  setDhcpFilterMode,
  openDhcpSortModal,
  showToast,
  apiFetch,
  fetchDeviceInfo,
  fetchTailscale,
  fetchAdbLiveTelemetry,
  filterAdbSms,
  filterAdbContacts,
  showNotificationToast,
  saveSmbGuestSetting,
  powerCycleUsbHub,
  fetchWifiConfig,
  fetchWifiClients,
  setWifiApFilter,
  wifiClientAction,
  renderWifiClients,
  loadSystemSettings,
  toggleSystemTimezoneMenu,
  filterSystemTimezoneOptions,
  selectSystemTimezone,
  applyCustomSystemTimezone,
  saveSystemSettingsPage,
  toggleScheduledAutoReboot,
  saveScheduledAutoRebootTime,
  saveWifiSettings,
  onToggleHe160,
  switchChannelAndEnableHe160,
  refreshWifi5DiagModal,
  scanNearbyWifi,
  connectToWifiNetwork,
  disconnectWifiWan,
  toggleWifiMasterPower,
  togglePasswordVisibility,
  fetchRepeaterStatus,
  toggleRepeaterEnabled,
  scanRepeaterWifi,
  openRepeaterConnectModal,
  closeRepeaterConnectModal,
  setRepeaterProto,
  toggleRepeaterAdvanced,
  openRepeaterHiddenNetworkModal,
  updateRepeaterManualSecurity,
  submitRepeaterConnect,
  disconnectRepeaterWifi,
  retryLastRepeaterConnect,
  refreshOperationModeBadge,
  loadOperationModePage,
  loadMeshNetworkPage,
  setApListSearch,
  setApListFilter,
  loadMoreApListNodes,
  renderOpModeApLists,
  drawMeshNodeIcon,
  selectRouterRole,
  stageRouterRole,
  confirmStagedRouterRole,
  toggleRepeaterScannerPanel,
  setOpModeLanDraftMode,
  onOpModeLanInput,
  discardOpModeLanDraft,
  saveOpModeLanDraft,
  toggleOpModeRoleSelector,
  setOpModeRoleSelectorExpanded,
  applyRoleRestrictions,
  renderRoleConfigPanel,
  toggleRoleRoaming,
  triggerMeshJoinNow,
  updateBridgeVlanSetting,
  toggleBridgeStp,
  toggleBridgeVlanFiltering,
  getRoleDisplayLabel,
  getDisabledPagesForRole,
  refreshOpModeDiscovery,
  openOpModeSwitchModal,
  closeOpModeSwitchModal,
  openOpModeRepeaterAction,
  setModalApIpType,
  setOpModeApIpType,
  submitOpModeSwitch,
  setLocalApIpType,
  applyLocalApIpSettings,
  toggleMainAutoSyncWifi,
  resyncMeshAps,
  openApRemoteConfigModal,
  closeApRemoteConfigModal,
  toggleApRemoteWifiOverride,
  toggleRemCustomWifi,
  saveRemoteApWifiPatch,
  saveRemoteApSystemPatch,
  setModalRemNodeIpType,
  copyMainWifiToRemoteModal,
  saveRemoteApWifi,
  saveRemoteApSystem,
  syncMainWifiToSingleAp,
  rebootRemoteAp,
  switchRemoteApToRouterMode,
  removeOfflineAp,
  fetchHwGesturesConfig,
  toggleHwLedAuto,
  openDhcpHistoryModal,
  closeDhcpHistoryModal,
  clearDhcpHistoryLedger,
  clearAllNotifications,
  deleteNotification,
  loadNotificationsPage,
  confirmOpenPortUrl,
  sendTerminalKey,
  initWebUiSettingsPage,
  toggleNotificationTrigger,
  loadNotificationTriggers,
  openNotificationSettingsModal,
  closeNotificationSettingsModal
};
