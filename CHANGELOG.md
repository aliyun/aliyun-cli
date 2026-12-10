# CHANGE LOG

Release notes are also published at https://github.com/aliyun/aliyun-cli/releases. This file summarizes the major changes in each version.

### v3.6.2

Updated the bundled OpenAPI metadata from `8139b8fbf4bf` to `d8754a527a91`. [Compare snapshots](https://github.com/aliyun/aliyun-openapi-meta/compare/8139b8fbf4bfdf0d2dd69baa1d1f4e9782d8023a...d8754a527a918480fec497b689e7cbac42ad0f33).

#### API changes

##### AgentCore

- API version `2026-08-04`
  - Added APIs: `BatchDeleteAgentFiles`, `CancelAgentFileUpload`, `CommitAgentFileUpload`, `CreateAgentDirectory`, `CreateAgentFileDownload`, `CreateAgentFileUpload`, `DeleteAgentFiles`, `GetAgentFilePreview`, `GetAgentFileTask`, `GetAgentFileUsage`, `ListAgentFileEntries`, `RefreshAgentFileUsage`.
  - `CreateExternalAgent`
    - Added: `formData body.adoptRuntime` (string), `formData body.adoptionMode` (string), `formData body.operatingSystem` (string).
  - `CreateWorkspace`
    - Added: `formData body.networkConfiguration.privateIngressEnabled` (bool).
  - `OfflineSkill`
    - Added: `formData body.force` (bool).
  - `UpdateExternalAgent`
    - Added: `formData body.adoptRuntime` (string), `formData body.operatingSystem` (string).
  - `UpdateWorkspace`
    - Added: `formData body.networkConfiguration.privateIngressEnabled` (bool).

##### AgentLoop

- API version `2026-05-20`
  - Added APIs: `CreateGym`, `DeleteGym`, `GetGym`, `InvokeGymAction`, `ListGyms`, `UpdateGym`.
  - `CreateExperimentPlan`
    - Added: `body config` (map<any>).
  - `CreatePipeline`
    - Added: `body executePolicy.scheduled.dataWindow` (string).
  - `UpdateExperimentPlan`
    - Added: `body config` (map<any>).
  - `UpdatePipeline`
    - Added: `body executePolicy.scheduled.dataWindow` (string).

##### AIDeepSign

- API version `2026-05-11`
  - Added APIs: `EmbedMultiChannelTextWatermark`, `EmbedStreamingTextWatermark`, `EmbedTextWatermark`, `ExtractTextWatermark`, `ListOssObject`.

##### Aidge

- API version `2026-04-28`
  - `AiTryOn`
    - Added: `query Quality` (string).

##### AlikafkaStreaming

- API version `2026-02-02`
  - `StartComputeInstance`
    - Added: `query SecurityGroup` (string).

##### APIG

- API version `2024-03-27`
  - Added APIs: `ChangeGatewaySpec`.
  - `CreateHttpApi`
    - Added: `body deployConfigs[].aiAutoRouterSubtype` (string), `body deployConfigs[].routeBackend.aiAutoRouterSubtype` (string), `body deployConfigs[].routeBackend.taskScenarioRouting` (object), `body deployConfigs[].routeBackend.taskScenarioRouting.fallbackModel` (object), `body deployConfigs[].routeBackend.taskScenarioRouting.fallbackModel.modelName` (string), `body deployConfigs[].routeBackend.taskScenarioRouting.fallbackModel.provider` (string), `body deployConfigs[].routeBackend.taskScenarioRouting.fallbackModel.serviceId` (string), `body deployConfigs[].routeBackend.taskScenarioRouting.scenarios` (array<object>), `body deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].code` (string), `body deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].description` (string), `body deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].target` (object), `body deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].target.modelName` (string), `body deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].target.provider` (string), `body deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].target.serviceId` (string), `body deployConfigs[].taskScenarioRouting` (object), `body deployConfigs[].taskScenarioRouting.fallbackModel` (object), `body deployConfigs[].taskScenarioRouting.fallbackModel.modelName` (string), `body deployConfigs[].taskScenarioRouting.fallbackModel.provider` (string), `body deployConfigs[].taskScenarioRouting.fallbackModel.serviceId` (string), `body deployConfigs[].taskScenarioRouting.scenarios` (array<object>), `body deployConfigs[].taskScenarioRouting.scenarios[].code` (string), `body deployConfigs[].taskScenarioRouting.scenarios[].description` (string), `body deployConfigs[].taskScenarioRouting.scenarios[].target` (object), `body deployConfigs[].taskScenarioRouting.scenarios[].target.modelName` (string), `body deployConfigs[].taskScenarioRouting.scenarios[].target.provider` (string), `body deployConfigs[].taskScenarioRouting.scenarios[].target.serviceId` (string).
  - `CreateHttpApiOperation`
    - Added: `body operations[].deployConfigs[].aiAutoRouterSubtype` (string), `body operations[].deployConfigs[].routeBackend.aiAutoRouterSubtype` (string), `body operations[].deployConfigs[].routeBackend.taskScenarioRouting` (object), `body operations[].deployConfigs[].routeBackend.taskScenarioRouting.fallbackModel` (object), `body operations[].deployConfigs[].routeBackend.taskScenarioRouting.fallbackModel.modelName` (string), `body operations[].deployConfigs[].routeBackend.taskScenarioRouting.fallbackModel.provider` (string), `body operations[].deployConfigs[].routeBackend.taskScenarioRouting.fallbackModel.serviceId` (string), `body operations[].deployConfigs[].routeBackend.taskScenarioRouting.scenarios` (array<object>), `body operations[].deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].code` (string), `body operations[].deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].description` (string), `body operations[].deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].target` (object), `body operations[].deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].target.modelName` (string), `body operations[].deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].target.provider` (string), `body operations[].deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].target.serviceId` (string), `body operations[].deployConfigs[].taskScenarioRouting` (object), `body operations[].deployConfigs[].taskScenarioRouting.fallbackModel` (object), `body operations[].deployConfigs[].taskScenarioRouting.fallbackModel.modelName` (string), `body operations[].deployConfigs[].taskScenarioRouting.fallbackModel.provider` (string), `body operations[].deployConfigs[].taskScenarioRouting.fallbackModel.serviceId` (string), `body operations[].deployConfigs[].taskScenarioRouting.scenarios` (array<object>), `body operations[].deployConfigs[].taskScenarioRouting.scenarios[].code` (string), `body operations[].deployConfigs[].taskScenarioRouting.scenarios[].description` (string), `body operations[].deployConfigs[].taskScenarioRouting.scenarios[].target` (object), `body operations[].deployConfigs[].taskScenarioRouting.scenarios[].target.modelName` (string), `body operations[].deployConfigs[].taskScenarioRouting.scenarios[].target.provider` (string), `body operations[].deployConfigs[].taskScenarioRouting.scenarios[].target.serviceId` (string).
  - `CreateHttpApiRoute`
    - Added: `body deployConfigs[].aiAutoRouterSubtype` (string), `body deployConfigs[].routeBackend.aiAutoRouterSubtype` (string), `body deployConfigs[].routeBackend.taskScenarioRouting` (object), `body deployConfigs[].routeBackend.taskScenarioRouting.fallbackModel` (object), `body deployConfigs[].routeBackend.taskScenarioRouting.fallbackModel.modelName` (string), `body deployConfigs[].routeBackend.taskScenarioRouting.fallbackModel.provider` (string), `body deployConfigs[].routeBackend.taskScenarioRouting.fallbackModel.serviceId` (string), `body deployConfigs[].routeBackend.taskScenarioRouting.scenarios` (array<object>), `body deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].code` (string), `body deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].description` (string), `body deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].target` (object), `body deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].target.modelName` (string), `body deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].target.provider` (string), `body deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].target.serviceId` (string), `body deployConfigs[].taskScenarioRouting` (object), `body deployConfigs[].taskScenarioRouting.fallbackModel` (object), `body deployConfigs[].taskScenarioRouting.fallbackModel.modelName` (string), `body deployConfigs[].taskScenarioRouting.fallbackModel.provider` (string), `body deployConfigs[].taskScenarioRouting.fallbackModel.serviceId` (string), `body deployConfigs[].taskScenarioRouting.scenarios` (array<object>), `body deployConfigs[].taskScenarioRouting.scenarios[].code` (string), `body deployConfigs[].taskScenarioRouting.scenarios[].description` (string), `body deployConfigs[].taskScenarioRouting.scenarios[].target` (object), `body deployConfigs[].taskScenarioRouting.scenarios[].target.modelName` (string), `body deployConfigs[].taskScenarioRouting.scenarios[].target.provider` (string), `body deployConfigs[].taskScenarioRouting.scenarios[].target.serviceId` (string).
  - `ImportHttpApi`
    - Added: `body deployConfigs[].aiAutoRouterSubtype` (string), `body deployConfigs[].routeBackend.aiAutoRouterSubtype` (string), `body deployConfigs[].routeBackend.taskScenarioRouting` (object), `body deployConfigs[].routeBackend.taskScenarioRouting.fallbackModel` (object), `body deployConfigs[].routeBackend.taskScenarioRouting.fallbackModel.modelName` (string), `body deployConfigs[].routeBackend.taskScenarioRouting.fallbackModel.provider` (string), `body deployConfigs[].routeBackend.taskScenarioRouting.fallbackModel.serviceId` (string), `body deployConfigs[].routeBackend.taskScenarioRouting.scenarios` (array<object>), `body deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].code` (string), `body deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].description` (string), `body deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].target` (object), `body deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].target.modelName` (string), `body deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].target.provider` (string), `body deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].target.serviceId` (string), `body deployConfigs[].taskScenarioRouting` (object), `body deployConfigs[].taskScenarioRouting.fallbackModel` (object), `body deployConfigs[].taskScenarioRouting.fallbackModel.modelName` (string), `body deployConfigs[].taskScenarioRouting.fallbackModel.provider` (string), `body deployConfigs[].taskScenarioRouting.fallbackModel.serviceId` (string), `body deployConfigs[].taskScenarioRouting.scenarios` (array<object>), `body deployConfigs[].taskScenarioRouting.scenarios[].code` (string), `body deployConfigs[].taskScenarioRouting.scenarios[].description` (string), `body deployConfigs[].taskScenarioRouting.scenarios[].target` (object), `body deployConfigs[].taskScenarioRouting.scenarios[].target.modelName` (string), `body deployConfigs[].taskScenarioRouting.scenarios[].target.provider` (string), `body deployConfigs[].taskScenarioRouting.scenarios[].target.serviceId` (string).
  - `ListAiModelProviders`
    - Added: `query includeTaskScenarioModels` (bool).
  - `UpdateHttpApi`
    - Added: `body deployConfigs[].aiAutoRouterSubtype` (string), `body deployConfigs[].routeBackend.aiAutoRouterSubtype` (string), `body deployConfigs[].routeBackend.taskScenarioRouting` (object), `body deployConfigs[].routeBackend.taskScenarioRouting.fallbackModel` (object), `body deployConfigs[].routeBackend.taskScenarioRouting.fallbackModel.modelName` (string), `body deployConfigs[].routeBackend.taskScenarioRouting.fallbackModel.provider` (string), `body deployConfigs[].routeBackend.taskScenarioRouting.fallbackModel.serviceId` (string), `body deployConfigs[].routeBackend.taskScenarioRouting.scenarios` (array<object>), `body deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].code` (string), `body deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].description` (string), `body deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].target` (object), `body deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].target.modelName` (string), `body deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].target.provider` (string), `body deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].target.serviceId` (string), `body deployConfigs[].taskScenarioRouting` (object), `body deployConfigs[].taskScenarioRouting.fallbackModel` (object), `body deployConfigs[].taskScenarioRouting.fallbackModel.modelName` (string), `body deployConfigs[].taskScenarioRouting.fallbackModel.provider` (string), `body deployConfigs[].taskScenarioRouting.fallbackModel.serviceId` (string), `body deployConfigs[].taskScenarioRouting.scenarios` (array<object>), `body deployConfigs[].taskScenarioRouting.scenarios[].code` (string), `body deployConfigs[].taskScenarioRouting.scenarios[].description` (string), `body deployConfigs[].taskScenarioRouting.scenarios[].target` (object), `body deployConfigs[].taskScenarioRouting.scenarios[].target.modelName` (string), `body deployConfigs[].taskScenarioRouting.scenarios[].target.provider` (string), `body deployConfigs[].taskScenarioRouting.scenarios[].target.serviceId` (string).
  - `UpdateHttpApiOperation`
    - Added: `body operation.deployConfigs[].aiAutoRouterSubtype` (string), `body operation.deployConfigs[].routeBackend.aiAutoRouterSubtype` (string), `body operation.deployConfigs[].routeBackend.taskScenarioRouting` (object), `body operation.deployConfigs[].routeBackend.taskScenarioRouting.fallbackModel` (object), `body operation.deployConfigs[].routeBackend.taskScenarioRouting.fallbackModel.modelName` (string), `body operation.deployConfigs[].routeBackend.taskScenarioRouting.fallbackModel.provider` (string), `body operation.deployConfigs[].routeBackend.taskScenarioRouting.fallbackModel.serviceId` (string), `body operation.deployConfigs[].routeBackend.taskScenarioRouting.scenarios` (array<object>), `body operation.deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].code` (string), `body operation.deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].description` (string), `body operation.deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].target` (object), `body operation.deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].target.modelName` (string), `body operation.deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].target.provider` (string), `body operation.deployConfigs[].routeBackend.taskScenarioRouting.scenarios[].target.serviceId` (string), `body operation.deployConfigs[].taskScenarioRouting` (object), `body operation.deployConfigs[].taskScenarioRouting.fallbackModel` (object), `body operation.deployConfigs[].taskScenarioRouting.fallbackModel.modelName` (string), `body operation.deployConfigs[].taskScenarioRouting.fallbackModel.provider` (string), `body operation.deployConfigs[].taskScenarioRouting.fallbackModel.serviceId` (string), `body operation.deployConfigs[].taskScenarioRouting.scenarios` (array<object>), `body operation.deployConfigs[].taskScenarioRouting.scenarios[].code` (string), `body operation.deployConfigs[].taskScenarioRouting.scenarios[].description` (string), `body operation.deployConfigs[].taskScenarioRouting.scenarios[].target` (object), `body operation.deployConfigs[].taskScenarioRouting.scenarios[].target.modelName` (string), `body operation.deployConfigs[].taskScenarioRouting.scenarios[].target.provider` (string), `body operation.deployConfigs[].taskScenarioRouting.scenarios[].target.serviceId` (string).

##### bailian

- API version `2023-12-29`
  - `ListIndexFileDetails`
    - Added: `query FileIds` (array<string>).
  - `ListIndices`
    - Added: `query IndexId` (string).

##### BssOpenApi

- API version `2023-09-30`
  - Added APIs: `ListConsumeDetailSummary`, `ListSplitDetailSummary`.

##### cams

- API version `2020-06-06`
  - `CreateChatFlow`
    - Added: `query Mode` (string).
  - `CreateChatFlowByImport`
    - Added: `query TemplateId` (int).

##### Chatbot

- API version `2022-04-08`
  - Added APIs: `ListSessionAnalysisResults`.

##### cloud-siem

- API version `2024-12-12`
  - `ListIncidents`
    - Added: `formData Flow` (string), `formData SnapshotId` (string).

##### Cloudauth-intl

- API version `2022-08-09`
  - Added APIs: `AddressVerifyPro`, `FaceAttributeCheck`, `FaceQualityCheck`, `FaceSearch`.

##### cr

- API version `2018-12-01`
  - Added APIs: `CreatePrivateLinkEndpoint`, `CreatePrivateLinkEndpointService`, `DeletePrivateLinkEndpoint`, `DeletePrivateLinkEndpointService`, `GetPrivateLinkEndpoint`, `GetPrivateLinkEndpointService`, `ListPrivateLinkEndpointServices`, `ListPrivateLinkEndpoints`.

##### DAS

- API version `2020-01-16`
  - Added APIs: `DescribeTopKeys`.

##### Dds

- API version `2015-12-01`
  - Added APIs: `TransformDBInstanceToEcs`.

##### Dms

- API version `2025-04-14`
  - `CreateCustomAgent`
    - Added: `query OntologyConfigList` (array<object>), `query OntologyConfigList[].BusinessSpaceId` (string), `query OntologyConfigList[].InstanceUuid` (string), `query OntologyConfigList[].KnowledgeSpaceId` (string).
  - `ListDataAgentSession`
    - Added: `query ExcludeSessionEntries` (array<string>).
  - `ModifyCustomAgent`
    - Added: `query OntologyConfigList` (array<object>), `query OntologyConfigList[].BusinessSpaceId` (string), `query OntologyConfigList[].InstanceUuid` (string), `query OntologyConfigList[].KnowledgeSpaceId` (string).

##### dms-enterprise

- API version `2018-11-01`
  - Added APIs: `UpdateOnlineDDLParams`.

##### ecd

- API version `2020-09-30`
  - Added APIs: `CreateUserOssPath`, `DeleteEduRoom`, `DescribeUserOssPath`, `GetExportTransferFileRecordsResult`, `GetP2PToken`, `GetSamlIdpMetadata`.
  - `DescribeInvocations`
    - Added: `query JobId` (string).

##### eds-user

- API version `2021-03-08`
  - Added APIs: `CancelSaseTasks`, `DescribeKeyContent`, `FileImportUsers`, `OperateThirdAppSecrets`, `TransferUserResources`.

##### EhpcInstant

- API version `2023-07-01`
  - Added APIs: `CreateFirewallPolicy`, `CreateSchedulingPolicy`, `CreateVpcConnection`, `DeleteFirewallPolicy`, `DeleteSchedulingPolicy`, `DeleteVpcConnection`, `DescribeFirewallPolicy`, `DescribeSchedulingPolicy`, `ListFirewallPolicies`, `ListSchedulingPolicies`, `ListVpcConnections`, `UpdateFirewallPolicy`, `UpdateSchedulingPolicy`.

##### elasticsearch

- API version `2017-06-13`
  - `UpdateInstance`
    - Added: `body warmNodeConfiguration.diskPreference` (string).
  - `UpgradeEngineVersion`
    - Added: `body skipSnapshotCheck` (bool).
  - `createInstance`
    - Added: `body warmNodeConfiguration.diskPreference` (string).

##### emr-serverless-spark

- API version `2023-08-08`
  - `CreateWorkspaceQueue`
    - Added: `body resourceSpec.exclusive` (bool), `body resourceSpec.minCu` (int).
  - `EditWorkspaceQueue`
    - Added: `body resourceSpec.exclusive` (bool), `body resourceSpec.minCu` (int).

##### ESA

- API version `2024-09-10`
  - `CreateRoutineRelatedRecord`
    - Added: `formData Env` (string).
  - `EditSiteWafSettings`
    - Added: `formData Settings.CookieAttribute` (object), `formData Settings.CookieAttribute.Enable` (bool), `formData Settings.CookieAttribute.TcAttribute` (string).

##### foasconsole

- API version `2021-10-28`
  - Added APIs: `BuyLxCommodity`, `CancelCloneNamespace`, `CloneNamespace`, `DescribeCloneNamespace`, `ModifyDns`, `ModifyInstanceMetadata`, `ModifyInstanceMonitorType`.

##### gpdb

- API version `2016-05-03`
  - `CreateSupabaseProject`
    - Added: `query EnableMultiTenant` (bool).
  - `UpdateSupabaseVersion`
    - Added: `query EnableMultiTenant` (bool).

##### hbr

- API version `2017-09-08`
  - `ExecutePolicyV2`
    - Added: `query All` (bool).

##### hdr

- API version `2017-09-25`
  - `DeleteProtectionGroup`
    - Added: `formData SitePairId` (string).
  - `DescribeNetworkMappings`
    - Added: `formData NetworkMappingId` (string).
  - `DescribeSitePairSecurityGroupMappings`
    - Added: `formData SecurityGroupMappingId` (string).
  - `DescribeZoneMappings`
    - Added: `formData SiteScopeType` (string), `formData ZoneMappingId` (string).

##### ICE

- API version `2020-11-09`
  - Added APIs: `DeleteCustomizedVoice`.

##### MaxCompute

- API version `2022-01-04`
  - Added APIs: `AddImage`, `AddMyFocusResource`, `AddTenantUsers`, `CheckRamRole`, `CheckTunnelAdditional`, `CreateCrossRegionReplication`, `CreateDisasterRecovery`, `CreateLivyServer`, `CreateMaterializedView`, `CreateNetworkLink`, `CreateQuotaRoutingRule`, `CreateSchema`, `CreateSparkSession`, `CreateTenantRole`, `DeleteCrossRegionReplication`, `DeleteDisasterRecovery`, `DeleteLivyServer`, `DeleteMaterializedView`, `DeleteSchema`, `DescribeRegions`, `ExistLxResources`, `GetAclAuthInfo`, `GetAutoMvDetail`, `GetAutoMvUtility`, `GetAutoMvUtilityByProject`, `GetAutoMvUtilityTrend`, `GetAutoMvUtilityTrendByProject`, `GetCrossRegionReplicationTrends`, `GetDiagnosisCount`, `GetDisasterRecovery`, `GetEcsQuotaUsage`, `GetEffectivePlan`, `GetErrorMsg`, `GetExistUserResourceRegion`, `GetFunctionInfo`, `GetFuxiSensor`, `GetIfSupportMultiAz`, `GetImage`, `GetLivyServer`, `GetLogviewTableDownloadUrl`, `GetMaterializedView`, `GetMaterializedViewsUtility`, `GetMaterializedViewsUtilityByProject`, `GetMatrixByParserTypeAndId`, `GetMvRecommendation`, `GetMvRecommendationsUtility`, `GetMvRecommendationsUtilityByProject`, `GetOperationHistory`, `GetQuotaRoutingRule`, `GetResourceInfo`, `GetSQLJobDiagnosis`, `GetSparkSession`, `GetStorageSuggestion`, `GetStorageSuggestionByProject`, `GetStorageSuggestionDownloadUrl`, `GetStorageSuggestionEstimateInfo`, `GetStorageSuggestionEstimateSummary`, `GetStorageSuggestionSummary`, `GetStorageSuggestionSummaryByProject`, `GetSubStatusHistory`, `GetTaskType`, `GetTenant`, `GetTenantRolePolicy`, `GetTenantSetting`, `GetUserInfoByProject`, `ListAllTenantRoles`, `ListAutoMv`, `ListAutoMvByProject`, `ListAutoMvProjects`, `ListAvailableReplicationRegions`, `ListCrossRegionRepTables`, `ListCrossRegionReplications`, `ListDisasterRecoveries`, `ListDisasterRecoveryAz`, `ListDisasterRecoveryPartitions`, `ListDisasterRecoveryTables`, `ListEndpointByRegion`, `ListImages`, `ListLivyServer`, `ListMaterializedViewJobInfo`, `ListMaterializedViews`, `ListMvRecommendationJobInfo`, `ListMvRecommendations`, `ListMvRecommendationsByProject`, `ListMyFocusResource`, `ListOutboundInternetAddress`, `ListProjectDrProgress`, `ListProjectMvRecommendations`, `ListQuotaRoutingRules`, `ListResourcePackage`, `ListSchemas`, `ListTablePartitions`, `ListTagResources`, `ListTenantObjectBindingsByAsync`, `ListTenantUsers`, `ListUserResource`, `ListUsersInfoByProject`, `ListVswZonesByRegion`, `LivyProxy`, `MessageInfo`, `OperateOdpsCatalog`, `PageQueryProjectUserInfo`, `PreviewTable`, `QueryParentTunnelMetric`, `RefreshSubUsers`, `RemoveImage`, `RemoveMyFocusResource`, `RemoveQuotaRoutingRule`, `RemoveTenantRole`, `RemoveTenantUsers`, `SaveLogview`, `SwitchCrossRegionReplication`, `TagResources`, `TriggerSQLJobDiagnosis`, `UntagResources`, `UpdateAutoMvProject`, `UpdateComputePayAsYouGoQuota`, `UpdateLivyServer`, `UpdateOutboundInternetAddress`, `UpdateProjectSecurity`, `UpdateProjectStatus`, `UpdateProjectTrustedProjects`, `UpdateQuotaRoutingRule`, `UpdateTenantRolePolicy`, `UpdateTenantRolesToUser`, `UpdateTenantSetting`.
  - `ChatSse`
    - Added: `query workflowRequest` (string).

##### ModelStudio

- API version `2026-02-10`
  - Added APIs: `DisableTelemetry`, `EnableTelemetry`, `GetTelemetrySettings`, `GetTelemetryStoreInstance`, `InitTelemetryStoreInstance`.

##### mssp

- API version `2016-12-28`
  - Removed APIs: `CreateServiceWorkOrder`, `DisposeServiceWorkOrder`, `DisposeWorkTask`, `PageServiceCustomer`, `SendCustomEvent`.

##### NAS

- API version `2017-06-26`
  - `CancelLifecycleRetrieveJob`
    - Added: `query FileSystemId` (string).
  - `CreateFileSystem`
    - Added: `query ReadCacheCapacity` (int).
  - `DescribePrice`
    - Added: `query ReadCacheCapacity` (int).
  - `RetryLifecycleRetrieveJob`
    - Added: `query FileSystemId` (string).
  - `UpgradeFileSystem`
    - Added: `query ReadCacheCapacity` (int).

##### nis

- API version `2021-12-16`
  - `CreateNetworkPath`
    - Added: `query SourceAliUid` (int), `query TargetAliUid` (int), `query UseMultiAccount` (bool).

##### Ons

- API version `2019-02-14`
  - `OnsGroupList`
    - Added: `query MaxResults` (int), `query NextToken` (string).
  - `OnsTopicList`
    - Added: `query MaxResults` (int), `query NextToken` (string).

##### OpenAgent

- API version `2026-08-01`
  - Added APIs: `CreateAttachmentsUploadTask`, `FinishAttachmentsUploadTask`, `GetWorkspaceFileUrl`, `ListArtifacts`, `ListAuthorizedJobSchedules`, `ListJobScheduleArtifacts`, `ListWorkspaceFiles`.

##### OssAgent

- API version `2026-06-22`
  - Added APIs: `GetCreditsQuota`, `GetCreditsUsage`, `SetCreditsQuota`.

##### pai-dlc

- API version `2020-12-03`
  - `CreateJob`
    - Added: `body JobSpecs[].ImageConfig.ImagePullPolicy` (string).
  - `UpdateJob`
    - Added: `body HotReplaceSpec` (object), `body HotReplaceSpec.PodNames` (array<string>), `body HotReplaceSpec.PreparationTimeoutSeconds` (int), `body JobSpecs[].ImageConfig.ImagePullPolicy` (string).

##### polardbx

- API version `2020-02-02`
  - Added APIs: `QueryShow`.

##### Rds

- API version `2014-08-15`
  - `ModifyBackupPolicy`
    - Added: `query DisablePublicAccess` (bool), `query HighFrequencyBackupRetentionPeriod` (int), `query IncrementBackupRetentionPeriod` (int).

##### RdsAi

- API version `2025-05-07`
  - `ListContextDatabaseSyncSourceTreeNodes`
    - Added: `query DiscoveryScope` (string), `query PageSize` (int), `query ParentKey` (string).
  - `StartContextDatabaseSyncRun`
    - Added: `query Force` (bool).
  - `StartContextDatabaseSyncSourceDiscovery`
    - Added: `query DiscoveryScope` (string), `query ParentKey` (string).

##### rtc

- API version `2018-01-11`
  - Removed APIs: `UpdateRecordTask`.

##### Sas

- API version `2018-12-03`
  - `CreateOpaStrategyNew`
    - Added: `query RegistryScope` (object), `query RegistryScope.Exclude` (array<object>), `query RegistryScope.Exclude[].Namespace` (string), `query RegistryScope.Exclude[].Registry` (string), `query RegistryScope.Exclude[].Repository` (string), `query RegistryScope.Include` (array<object>), `query RegistryScope.Include[].Namespace` (string), `query RegistryScope.Include[].Registry` (string), `query RegistryScope.Include[].Repository` (string).
  - `DescribeCheckWarningDetail`
    - Added: `query Source` (string).
  - `UpdateOpaStrategyNew`
    - Added: `query RegistryScope` (object), `query RegistryScope.Clear` (bool), `query RegistryScope.Exclude` (array<object>), `query RegistryScope.Exclude[].Namespace` (string), `query RegistryScope.Exclude[].Registry` (string), `query RegistryScope.Exclude[].Repository` (string), `query RegistryScope.Include` (array<object>), `query RegistryScope.Include[].Namespace` (string), `query RegistryScope.Include[].Registry` (string), `query RegistryScope.Include[].Repository` (string).

##### Sddp

- API version `2026-01-20`
  - Added APIs: `CreateAuditRule`, `ListAuditRiskRules`.

##### selectdb

- API version `2023-05-22`
  - Added APIs: `CreateAIResource`, `DescribeAIResource`.

##### VoiceNavigator

- API version `2018-06-12`
  - `ModifyInstance`
    - Added: `query SharedConcurrencyEnabled` (bool), `query SharedHybridConcurrencyEnabled` (bool).

##### Vpc

- API version `2016-04-28`
  - `CreateVpnAttachment`
    - Added: `formData TunnelOptionsSpecification[].TunnelBgpConfig.LocalBgpIpv6` (string), `formData TunnelOptionsSpecification[].TunnelBgpConfig.TunnelIpv6Cidr` (string), `query LocalIpv6Subnet` (string), `query RemoteIpv6Subnet` (string), `query TunnelInsideIpVersion` (string).
  - `DescribeVpnAttachments`
    - Added: `query TunnelInsideIpVersion` (string).
  - `ModifyVpnAttachmentAttribute`
    - Added: `formData TunnelOptionsSpecification[].TunnelBgpConfig.LocalBgpIpv6` (string), `formData TunnelOptionsSpecification[].TunnelBgpConfig.TunnelIpv6Cidr` (string), `query LocalIpv6Subnet` (string), `query RemoteIpv6Subnet` (string).

##### WebsiteBuild

- API version `2025-04-29`
  - Added APIs: `AddAppLoginMethod`, `ListAppLoginMethods`, `RemoveAppLoginMethod`, `ReportGenerationTarget`, `StartAppInstanceLoginForPartner`, `VerifyAppInstanceLoginForPartner`.

##### WinNexo

- API version `2026-05-12`
  - Added APIs: `SubmitWorkflowNodeMessage`.
  - `SendAsyncChatMessage`
    - Added: `formData mcpCredentialParameters` (map<string>).
  - `SendChatMessage`
    - Added: `formData mcpCredentialParameters` (map<string>).

##### wyota

- API version `2021-04-20`
  - Added APIs: `BatchAddRgToSdn`, `BatchUnbindDevices`, `CheckSdnInEffect`, `DeleteCustomProxyServer`, `DeleteEnvTestReport`, `GetOrCreateAgwBindToken`, `ListIpGeolocation`, `ModifySdnName`, `UnbindSdnDevice`.

### v3.6.1

- Updated the host CLI User-Agent to `1.0.0`.
- Refreshed the bundled OpenAPI metadata to snapshot `8139b8f`, adding 31 APIs and removing 1 across the bundled products.

#### API changes

New APIs (31) were added across `aidge`, `aiworkspace`, `alb`, `apig`, `bdrc`, `dysmsapi`, `vpc`, `vpcipam`, `winnexo`, and `yike`. Notable additions include the `bdrc` (`2023-08-08`) agent-session operations (`CreateAgentSession`, `SendAgentMessage`, `StreamAgentEvents`, `ListAgentEvents`, and related lifecycle calls) and two `yike` (`2026-07-07`) video-enhance operations (`SubmitVideoEnhanceJob`, `GetVideoEnhanceJob`).

The following API is no longer available in the bundled metadata:

| Product | API version | Removed API |
| --- | --- | --- |
| `agenthitldata` | `2026-08-10` | `GetApprovalDetail` |

### v3.6.0

- Added `--action allow` to `aliyun configure safety-policy add`, including in-place updates for an existing pattern; `forbid` remains an alias for `confirm` and the first-match ordering is unchanged.
- Fixed safety-policy to match on the user-supplied product name so that, under `--force`, locally unlisted products are no longer blocked incorrectly.
- Added `aliyun extension update` and unified update checks with `aliyun upgrade --check`; extensions now update explicitly instead of the previous silent `cliext` upgrade.
- Fixed OpenAPI V4 signing: the product code is normalized for case and large camelCase commands are supported; query parameters in ROA routes are only split when V4 signing applies.
- Hardened legacy API calls by rejecting lossy detached negative values, and surfaced `AccessDeniedDetail` details for AI-mode v1 errors.
- Unified default kebab-case connection (5s) and read (10s) timeouts, while keeping SSE requests exempt from the overall read deadline.
- Honored `--version` together with `--force` for RESTful two-argument commands.
- Refreshed the bundled OpenAPI metadata to snapshot `fa71c1e4`, adding 474 APIs. IMM commands continue to default to `2020-09-30` in both command styles.
- Corrected parameter examples in the bundled metadata so that help renders for six commands across alidns, domain, eflo-controller, and emr-serverless-spark.
- CI: each cloud integration job now uses its own private temporary OSS bucket.

#### API removals and version changes

The following 24 APIs are no longer available in the bundled CLI metadata. The last column shows how callers could reach each API in v3.5.4.

| Product | API version | Removed APIs | v3.5.4 usage |
| --- | --- | --- | --- |
| `datalake` | `2020-07-10` | `CancelQuery`, `GetQueryResult`, `RunMigrationWorkflow`, `Search`, `SearchAcrossCatalog`, `StopMigrationWorkflow`, `SubmitQuery` | Default version |
| `sae` | `2019-05-06` | `CreateWebApplication`, `DeleteWebApplication`, `DescribeWebApplication`, `ListWebApplications`, `StartWebApplication`, `StopWebApplication`, `UpdateWebApplication` | Default version |
| `rtc-white-board` | `2020-12-14` | `DescribeWhiteBoardRecordings` | Default version |
| `safconsole` | `2025-05-21` | `DescribePocTaskList` | Default version |
| `yike` | `2026-07-07` | `GetRemakeScriptJob`, `GetVideoRemakeJob`, `GetVideoRenderJob`, `SubmitRemakeScriptJob`, `SubmitVideoRemakeJob`, `SubmitVideoRenderJob` | Explicit version |
| `xtee` | `2021-09-10` | `DescribeQueryVariableDetail`, `DescribeQueryVariablePageList` | Explicit version |

QwenB2BChat now defaults to `2026-11-27`. If your scripts explicitly select `2026-11-05`, update them to `2026-11-27`. The new version includes all three API names from the retired version (`Chat`, `OpenService`, and `StreamVoice`).

### v3.5.4

- Migrated the default legacy OpenAPI transport to the Alibaba Cloud SDK V2 runtime, added V4 signing for kebab-case OpenAPI commands, and added global Alibaba Cloud endpoint suffix overrides.
- Added `--cli-input-json` for loading OpenAPI parameters from a JSON file and improved API and parameter suggestions by ranking more relevant results first.
- Added background update checks for the CLI and installed plugins, plus `aliyun upgrade --check` for on-demand checks. Updates still require an explicit install or upgrade action.
- Fixed endpoint handling for metadata commands, enabled proper streaming for DAS SSE APIs, and kept custom User-Agent segments consistent across OpenAPI execution paths.
- Kept `version`, `help`, and `configure` available when the CLI configuration file is invalid.
- Extended sensitive value redaction to nested form values and upstream MCP transport errors, and improved telemetry classification for built-in OSS commands.
- Clarified that `aliyun-reload` replaces the system disk and reinstalls the operating system. Before proceeding, it displays the target instance, region, and image and warns about data loss.

### v3.5.1

- Added a shared `schemaVersion: "v1"` to AI-mode OpenAPI and OSS error envelopes, and structured initial configuration-loading failures in AI mode. Preserved non-AI output, existing exit statuses, and the separately versioned OSS extension.

- Added opt-in built-in OSS JSON/JSONL listings with bounded pages and resumable cursors, structured errors with recovery guidance, and non-interactive confirmation handling. Added local validation and read-only plans for single-file uploads and single-object deletion, plus exclusive JSONL failure reports for `cp`/`sync`. See the [OSS automation guide](docs/en/oss.md) ([简体中文](docs/zh-CN/oss.md)) for supported operations and contract limits.
- Fixed the built-in OSS bridge to preserve option order and `--`, propagate parser and service errors, pass profile region/timeouts/retry budgets, and refresh host credentials at request time without appending resolved credentials to argv. Retry loops stop on permanent errors and ambiguous write failures, with jittered backoff for eligible retries. `aliyun oss update` now directs users to update the host CLI through its installation method.
- Added queryable product endpoints to machine-readable Help and case-insensitive product routing for in-process OpenAPI commands. Added `ALIBABA_CLOUD_CLI_AGENT_INTEGRATION` controls for automatic AI mode and expanded Agent detection and User-Agent identification.
- Hardened safety-policy parsing and environment overrides to fail closed on invalid configuration. Documented command-spelling matching, startup errors, and exit statuses; API aliases and PascalCase/kebab-case spellings remain separate policy matches.
- Fixed dry-run redaction for JSON, form bodies, and embedded JSON values based on body content, and limited legacy FNF request-signing compatibility to the intended products.
- Hardened plugin archive extraction, package replacement, and download URL diagnostics. Newly installed metadata plugins can now execute in the current process.
- Fixed installation to prefer native macOS architecture packages and reject incomplete release downloads. Prerelease versions no longer update the stable latest pointer; expanded required CI checks to cover CLI extensions and cross-platform behavior.

### v3.5.0

- Introduced a unified OpenAPI runtime backed by canonical, bundled metadata, with lazy loading and consistent behavior across built-in and plugin-provided APIs.
- Added lowercase kebab-case commands and parameters alongside the existing PascalCase syntax, while preserving legacy command compatibility and improving command, API, and parameter validation.
- Added versioned machine-readable Help with `--cli-output json`, including hierarchical request/response sections, Help search, response schemas, query examples, and navigation hints for automation.
- Added agent-aware AI mode with structured error output, spelling suggestions, actionable recovery guidance, and safer fail-closed handling for invalid safety-policy files.
- Improved OpenAPI request construction for RPC, ROA, form data, paths, arrays, maps, nested composite parameters, direct bodies, API versions, and endpoint resolution.
- **Breaking change:** Aligned the product catalog and API versions with the public OpenAPI portal by removing the retired `acm`, `aigen`, `Ddi`, `scdn`, `scsp`, `viapi-regen`, and `WebPlus` products, and replacing the unavailable legacy API versions used by PascalCase commands for `Domain` (`2016-05-11`) and `Qualitycheck` (`2016-08-01`) with `2018-01-29` and `2019-01-15`, respectively. The retired products and legacy API versions are no longer available; existing scripts must migrate to supported products and API versions.
- Expanded plugin metadata and installation support, enforced minimum CLI versions, and hardened plugin names and installation paths against directory traversal.
- Hardened the MCP proxy by redacting sensitive logs and bounding request, connection, and upstream-header resource usage without terminating established SSE streams; also added finite CloudSSO HTTP timeouts and safer response handling.
- Added comprehensive English and Simplified Chinese documentation for configuration, usage, plugins, MCP, OpenTelemetry, and machine-facing interfaces.
- Upgraded the minimum Go version to 1.25.14, refreshed security-sensitive dependencies, and strengthened CI and release validation for the runtime and packed metadata.

### v3.0.0 GA Version

- refactoring cli package design, support composite flag with fields
- refactoring openapi package design, make it more extensible
- support `--quiet` flag
- support `--dryrun` flag
- support `aliyun oss --profile xxx`

### 0.81

- support `--output`
- support `--waiter`
- use `go -ldflags` to enable single Version in Makefile

### 0.80

- support auto completion for zsh/bash
- fix bugs for RepeatList parameter
- refactoring RamRoleArn and EcsRamRole authenticate flow
- oss command can support RamRoleArn and EcsRamRole authenticate mode
- oss command can support --profile and other configure flags

### 0.70

- integrate `ossutil` toolset with aliyun-cli
- optimize `--help` command messages
- config flags (such as ak, profile, sts) can used with openapi call
- support `configure delete`
- fix bug with restful force call

### 0.61

- support --all-pages flags to merge pager APIs

### 0.60

- support suggestions
- optimized error and help message
- integrate more completion of metadata
- fix some caller bugs

### 0.50

- support i18n `aliyun-openapi-meta`
- full support `configure [get|set|list]` command
- optimize help
- support `--quiet` flag

### 0.33

- fix bug for error processing when rpc/restful call
- auto add Content-Type header for restful call

### 0.32

- auto migrate legacy settings

### 0.31

- fix bug of check parameters, skip Action, Region parameters
- support `aliyun configure list` command

### 0.30

- integrate with 64 products meta
- implemented help command for product and api
- support fully certificated mode AK|StsToken|RamRoleArn|EcsRamRole|RsaKeyPair,

### 0.16

- support --content-type flag to set Header
- support --body-file flat to use file as body input

### 0.15

- support ecs-ram-role
- fix cross platform build problem
- test after configure

### 0.12

- fix bug for configure
- ignore case of ProductName

### 0.11

- Support simple ROA call

### 0.1

- Refactoring with golang
- Basic configure
- Auto endpoint locator
- 2018.1.11
