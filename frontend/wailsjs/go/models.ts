export namespace agent {
	
	export class ActiveChatTurn {
	    runId: string;
	    messageId: string;
	    startedAt: number;
	
	    static createFrom(source: any = {}) {
	        return new ActiveChatTurn(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.runId = source["runId"];
	        this.messageId = source["messageId"];
	        this.startedAt = source["startedAt"];
	    }
	}
	export class QueueInfo {
	    id: string;
	    convId: string;
	    text: string;
	    position: number;
	    messageId?: string;
	    state?: string;
	
	    static createFrom(source: any = {}) {
	        return new QueueInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.convId = source["convId"];
	        this.text = source["text"];
	        this.position = source["position"];
	        this.messageId = source["messageId"];
	        this.state = source["state"];
	    }
	}
	export class Submission {
	    id: string;
	    conversationId: string;
	    text: string;
	    skill?: string;
	    attachmentIds: string[];
	    inputs?: store.MessageInput[];
	
	    static createFrom(source: any = {}) {
	        return new Submission(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.conversationId = source["conversationId"];
	        this.text = source["text"];
	        this.skill = source["skill"];
	        this.attachmentIds = source["attachmentIds"];
	        this.inputs = this.convertValues(source["inputs"], store.MessageInput);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SubmissionReceipt {
	    messageId: string;
	    createdAt: number;
	
	    static createFrom(source: any = {}) {
	        return new SubmissionReceipt(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.messageId = source["messageId"];
	        this.createdAt = source["createdAt"];
	    }
	}

}

export namespace browser {
	
	export class DetectedBrowser {
	    name: string;
	    path: string;
	    family: string;
	    active: boolean;
	
	    static createFrom(source: any = {}) {
	        return new DetectedBrowser(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.path = source["path"];
	        this.family = source["family"];
	        this.active = source["active"];
	    }
	}
	export class Platform {
	    id: string;
	    name: string;
	    baseUrl: string;
	    loginUrl: string;
	    probeUrl: string;
	    probeLoggedIn: string;
	    probeLoggedOut: string;
	
	    static createFrom(source: any = {}) {
	        return new Platform(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.baseUrl = source["baseUrl"];
	        this.loginUrl = source["loginUrl"];
	        this.probeUrl = source["probeUrl"];
	        this.probeLoggedIn = source["probeLoggedIn"];
	        this.probeLoggedOut = source["probeLoggedOut"];
	    }
	}
	export class StatusInfo {
	    platform: Platform;
	    status: string;
	    detail?: string;
	
	    static createFrom(source: any = {}) {
	        return new StatusInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.platform = this.convertValues(source["platform"], Platform);
	        this.status = source["status"];
	        this.detail = source["detail"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class StatusInfoAll {
	    profileRoot: string;
	    active?: string;
	    family?: string;
	    headless: boolean;
	    running: boolean;
	    detected: DetectedBrowser[];
	    platforms: StatusInfo[];
	
	    static createFrom(source: any = {}) {
	        return new StatusInfoAll(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.profileRoot = source["profileRoot"];
	        this.active = source["active"];
	        this.family = source["family"];
	        this.headless = source["headless"];
	        this.running = source["running"];
	        this.detected = this.convertValues(source["detected"], DetectedBrowser);
	        this.platforms = this.convertValues(source["platforms"], StatusInfo);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace desktop {
	
	export class Preferences {
	    notifications: boolean;
	    closeToTray: boolean;
	    startAtLogin: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Preferences(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.notifications = source["notifications"];
	        this.closeToTray = source["closeToTray"];
	        this.startAtLogin = source["startAtLogin"];
	    }
	}
	export class Status {
	    available: boolean;
	    permission: string;
	    platform: string;
	    devMode: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Status(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.available = source["available"];
	        this.permission = source["permission"];
	        this.platform = source["platform"];
	        this.devMode = source["devMode"];
	    }
	}

}

export namespace gateway {
	
	export class Result {
	    taskId?: string;
	    status: string;
	    error?: string;
	    summary?: registry.SummarySpec;
	    artifacts?: registry.ArtifactRef[];
	
	    static createFrom(source: any = {}) {
	        return new Result(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.taskId = source["taskId"];
	        this.status = source["status"];
	        this.error = source["error"];
	        this.summary = this.convertValues(source["summary"], registry.SummarySpec);
	        this.artifacts = this.convertValues(source["artifacts"], registry.ArtifactRef);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace main {
	
	export class AffectedAssetView {
	    asset: store.Asset;
	    role: string;
	    source: string;
	
	    static createFrom(source: any = {}) {
	        return new AffectedAssetView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.asset = this.convertValues(source["asset"], store.Asset);
	        this.role = source["role"];
	        this.source = source["source"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class AssetEdgeView {
	    relation: string;
	    direction: string;
	    asset: store.Asset;
	
	    static createFrom(source: any = {}) {
	        return new AssetEdgeView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.relation = source["relation"];
	        this.direction = source["direction"];
	        this.asset = this.convertValues(source["asset"], store.Asset);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class EvidenceRef {
	    ref: string;
	    kind: string;
	    id: string;
	    found: boolean;
	    summary?: string;
	    origin?: string;
	    timestamp?: number;
	    taskId?: string;
	    conversationId?: string;
	
	    static createFrom(source: any = {}) {
	        return new EvidenceRef(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ref = source["ref"];
	        this.kind = source["kind"];
	        this.id = source["id"];
	        this.found = source["found"];
	        this.summary = source["summary"];
	        this.origin = source["origin"];
	        this.timestamp = source["timestamp"];
	        this.taskId = source["taskId"];
	        this.conversationId = source["conversationId"];
	    }
	}
	export class AssetFindingView {
	    finding: store.Finding;
	    evidence: EvidenceRef[];
	
	    static createFrom(source: any = {}) {
	        return new AssetFindingView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.finding = this.convertValues(source["finding"], store.Finding);
	        this.evidence = this.convertValues(source["evidence"], EvidenceRef);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class AssetDetailView {
	    asset: store.Asset;
	    relatedFindings: AssetFindingView[];
	    coverage: store.CoverageEntry[];
	    observations: store.AssetObservation[];
	    edges: AssetEdgeView[];
	
	    static createFrom(source: any = {}) {
	        return new AssetDetailView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.asset = this.convertValues(source["asset"], store.Asset);
	        this.relatedFindings = this.convertValues(source["relatedFindings"], AssetFindingView);
	        this.coverage = this.convertValues(source["coverage"], store.CoverageEntry);
	        this.observations = this.convertValues(source["observations"], store.AssetObservation);
	        this.edges = this.convertValues(source["edges"], AssetEdgeView);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	export class AttachmentEvidencePreview {
	    attachmentId: string;
	    filename: string;
	    sizeBytes: number;
	    lines: string[];
	    truncated: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AttachmentEvidencePreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.attachmentId = source["attachmentId"];
	        this.filename = source["filename"];
	        this.sizeBytes = source["sizeBytes"];
	        this.lines = source["lines"];
	        this.truncated = source["truncated"];
	    }
	}
	export class AttachmentInfo {
	    id: string;
	    filename: string;
	    path: string;
	    sizeBytes: number;
	    lineCount: number;
	    kind?: string;
	    excerpt?: string;
	    excerptTruncated?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AttachmentInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.filename = source["filename"];
	        this.path = source["path"];
	        this.sizeBytes = source["sizeBytes"];
	        this.lineCount = source["lineCount"];
	        this.kind = source["kind"];
	        this.excerpt = source["excerpt"];
	        this.excerptTruncated = source["excerptTruncated"];
	    }
	}
	export class ScopeEnforcement {
	    modeEnabled: boolean;
	    active: boolean;
	    reason: string;
	
	    static createFrom(source: any = {}) {
	        return new ScopeEnforcement(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.modeEnabled = source["modeEnabled"];
	        this.active = source["active"];
	        this.reason = source["reason"];
	    }
	}
	export class ScopeDefinition {
	    configured: boolean;
	    loaded: boolean;
	    included: number;
	    excluded: number;
	    platform?: string;
	    handle?: string;
	    name?: string;
	    policyUrl?: string;
	    syncedAt?: number;
	    bugHuntingMode?: string;
	
	    static createFrom(source: any = {}) {
	        return new ScopeDefinition(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.configured = source["configured"];
	        this.loaded = source["loaded"];
	        this.included = source["included"];
	        this.excluded = source["excluded"];
	        this.platform = source["platform"];
	        this.handle = source["handle"];
	        this.name = source["name"];
	        this.policyUrl = source["policyUrl"];
	        this.syncedAt = source["syncedAt"];
	        this.bugHuntingMode = source["bugHuntingMode"];
	    }
	}
	export class AuthorizedScopeStatus {
	    projectId: string;
	    definition: ScopeDefinition;
	    enforcement: ScopeEnforcement;
	
	    static createFrom(source: any = {}) {
	        return new AuthorizedScopeStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.projectId = source["projectId"];
	        this.definition = this.convertValues(source["definition"], ScopeDefinition);
	        this.enforcement = this.convertValues(source["enforcement"], ScopeEnforcement);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class BinaryAlternative {
	    name: string;
	    found: boolean;
	
	    static createFrom(source: any = {}) {
	        return new BinaryAlternative(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.found = source["found"];
	    }
	}
	export class BinaryRequirement {
	    requirement: string;
	    alternatives: BinaryAlternative[];
	    satisfied: boolean;
	
	    static createFrom(source: any = {}) {
	        return new BinaryRequirement(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.requirement = source["requirement"];
	        this.alternatives = this.convertValues(source["alternatives"], BinaryAlternative);
	        this.satisfied = source["satisfied"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class BugHuntingStatus {
	    enabled: boolean;
	    scopeLoaded: boolean;
	    guardActive: boolean;
	
	    static createFrom(source: any = {}) {
	        return new BugHuntingStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.scopeLoaded = source["scopeLoaded"];
	        this.guardActive = source["guardActive"];
	    }
	}
	export class ChatFilePreview {
	    name: string;
	    text?: string;
	    image?: string;
	    format: string;
	    truncated?: boolean;
	    sizeBytes: number;
	    externalOpen?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ChatFilePreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.text = source["text"];
	        this.image = source["image"];
	        this.format = source["format"];
	        this.truncated = source["truncated"];
	        this.sizeBytes = source["sizeBytes"];
	        this.externalOpen = source["externalOpen"];
	    }
	}
	export class ChatSkillInfo {
	    name: string;
	    description: string;
	
	    static createFrom(source: any = {}) {
	        return new ChatSkillInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.description = source["description"];
	    }
	}
	export class ConversationDetail {
	    id: string;
	    title: string;
	    createdAt: number;
	    updatedAt: number;
	    workspaceId: string;
	    ephemeral?: boolean;
	    messages: store.Message[];
	    activeTurn?: agent.ActiveChatTurn;
	    attachmentReceipts: store.AttachmentReceipt[];
	
	    static createFrom(source: any = {}) {
	        return new ConversationDetail(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	        this.workspaceId = source["workspaceId"];
	        this.ephemeral = source["ephemeral"];
	        this.messages = this.convertValues(source["messages"], store.Message);
	        this.activeTurn = this.convertValues(source["activeTurn"], agent.ActiveChatTurn);
	        this.attachmentReceipts = this.convertValues(source["attachmentReceipts"], store.AttachmentReceipt);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class CustomProvidersSaveRequest {
	    providers: providerapi.CustomProvider[];
	    expectedRevision: string;
	    dropInvalid?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new CustomProvidersSaveRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.providers = this.convertValues(source["providers"], providerapi.CustomProvider);
	        this.expectedRevision = source["expectedRevision"];
	        this.dropInvalid = source["dropInvalid"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class CustomProvidersView {
	    list: providerapi.CustomProvider[];
	    active: string;
	    revision: string;
	    issues?: providerapi.CustomProviderIssue[];
	    activeError?: string;
	
	    static createFrom(source: any = {}) {
	        return new CustomProvidersView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.list = this.convertValues(source["list"], providerapi.CustomProvider);
	        this.active = source["active"];
	        this.revision = source["revision"];
	        this.issues = this.convertValues(source["issues"], providerapi.CustomProviderIssue);
	        this.activeError = source["activeError"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DesktopView {
	    preferences: desktop.Preferences;
	    status: desktop.Status;
	
	    static createFrom(source: any = {}) {
	        return new DesktopView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.preferences = this.convertValues(source["preferences"], desktop.Preferences);
	        this.status = this.convertValues(source["status"], desktop.Status);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class FindingDetailView {
	    finding: store.Finding;
	    asset?: store.Asset;
	    assets: AffectedAssetView[];
	    evidence: EvidenceRef[];
	    events: store.FindingEvent[];
	    retests: store.FindingRetest[];
	
	    static createFrom(source: any = {}) {
	        return new FindingDetailView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.finding = this.convertValues(source["finding"], store.Finding);
	        this.asset = this.convertValues(source["asset"], store.Asset);
	        this.assets = this.convertValues(source["assets"], AffectedAssetView);
	        this.evidence = this.convertValues(source["evidence"], EvidenceRef);
	        this.events = this.convertValues(source["events"], store.FindingEvent);
	        this.retests = this.convertValues(source["retests"], store.FindingRetest);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class HexRow {
	    offset: number;
	    hex: string;
	    ascii: string;
	
	    static createFrom(source: any = {}) {
	        return new HexRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.offset = source["offset"];
	        this.hex = source["hex"];
	        this.ascii = source["ascii"];
	    }
	}
	export class HexDump {
	    path: string;
	    filename: string;
	    size: number;
	    sha256: string;
	    offset: number;
	    eof: boolean;
	    rows: HexRow[];
	
	    static createFrom(source: any = {}) {
	        return new HexDump(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.filename = source["filename"];
	        this.size = source["size"];
	        this.sha256 = source["sha256"];
	        this.offset = source["offset"];
	        this.eof = source["eof"];
	        this.rows = this.convertValues(source["rows"], HexRow);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class MCPServerTestView {
	    tools: string[];
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new MCPServerTestView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.tools = source["tools"];
	        this.error = source["error"];
	    }
	}
	export class MCPSettingsView {
	    servers: mcp.ServerConfig[];
	    status: mcp.ServerStatus[];
	
	    static createFrom(source: any = {}) {
	        return new MCPSettingsView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.servers = this.convertValues(source["servers"], mcp.ServerConfig);
	        this.status = this.convertValues(source["status"], mcp.ServerStatus);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MentionInfo {
	    ref: string;
	    kind: string;
	    sizeBytes: number;
	    dir: boolean;
	
	    static createFrom(source: any = {}) {
	        return new MentionInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ref = source["ref"];
	        this.kind = source["kind"];
	        this.sizeBytes = source["sizeBytes"];
	        this.dir = source["dir"];
	    }
	}
	export class OAuthStatusView {
	    connected: boolean;
	    expiresAt?: number;
	
	    static createFrom(source: any = {}) {
	        return new OAuthStatusView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.connected = source["connected"];
	        this.expiresAt = source["expiresAt"];
	    }
	}
	export class PlaybookStep {
	    tool: string;
	    params?: Record<string, any>;
	
	    static createFrom(source: any = {}) {
	        return new PlaybookStep(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.tool = source["tool"];
	        this.params = source["params"];
	    }
	}
	export class Playbook {
	    id: string;
	    name: string;
	    description?: string;
	    steps: PlaybookStep[];
	    createdAt: number;
	
	    static createFrom(source: any = {}) {
	        return new Playbook(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.description = source["description"];
	        this.steps = this.convertValues(source["steps"], PlaybookStep);
	        this.createdAt = source["createdAt"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PlaybookDependency {
	    name: string;
	    kind: string;
	    required: boolean;
	    satisfied: boolean;
	    alternatives?: BinaryAlternative[];
	    usedBySteps?: number[];
	
	    static createFrom(source: any = {}) {
	        return new PlaybookDependency(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.kind = source["kind"];
	        this.required = source["required"];
	        this.satisfied = source["satisfied"];
	        this.alternatives = this.convertValues(source["alternatives"], BinaryAlternative);
	        this.usedBySteps = source["usedBySteps"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PlaybookInputField {
	    step: number;
	    tool: string;
	    name: string;
	    type: string;
	    required: boolean;
	    default?: any;
	    description?: string;
	    enum?: string[];
	    min?: number;
	    max?: number;
	    schema?: Record<string, any>;
	    value: any;
	    usesSlot?: boolean;
	    usesSlotRefs?: number[];
	    missing?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PlaybookInputField(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.step = source["step"];
	        this.tool = source["tool"];
	        this.name = source["name"];
	        this.type = source["type"];
	        this.required = source["required"];
	        this.default = source["default"];
	        this.description = source["description"];
	        this.enum = source["enum"];
	        this.min = source["min"];
	        this.max = source["max"];
	        this.schema = source["schema"];
	        this.value = source["value"];
	        this.usesSlot = source["usesSlot"];
	        this.usesSlotRefs = source["usesSlotRefs"];
	        this.missing = source["missing"];
	    }
	}
	export class ToolAvailabilityInfo {
	    name: string;
	    available: boolean;
	    binaries?: string[];
	    missing?: string[];
	    requirements?: BinaryRequirement[];
	    requiresPrivilege: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ToolAvailabilityInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.available = source["available"];
	        this.binaries = source["binaries"];
	        this.missing = source["missing"];
	        this.requirements = this.convertValues(source["requirements"], BinaryRequirement);
	        this.requiresPrivilege = source["requiresPrivilege"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PlaybookStepInspection {
	    step: number;
	    tool: string;
	    description?: string;
	    category?: string;
	    kind?: string;
	    riskLevel?: string;
	    inputKind?: string;
	    offensive?: boolean;
	    requiresPrivilege?: boolean;
	    binaries?: string[];
	    availability?: ToolAvailabilityInfo;
	    params: Record<string, any>;
	    cleanParams?: Record<string, any>;
	    fields: PlaybookInputField[];
	    validationError?: string;
	
	    static createFrom(source: any = {}) {
	        return new PlaybookStepInspection(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.step = source["step"];
	        this.tool = source["tool"];
	        this.description = source["description"];
	        this.category = source["category"];
	        this.kind = source["kind"];
	        this.riskLevel = source["riskLevel"];
	        this.inputKind = source["inputKind"];
	        this.offensive = source["offensive"];
	        this.requiresPrivilege = source["requiresPrivilege"];
	        this.binaries = source["binaries"];
	        this.availability = this.convertValues(source["availability"], ToolAvailabilityInfo);
	        this.params = source["params"];
	        this.cleanParams = source["cleanParams"];
	        this.fields = this.convertValues(source["fields"], PlaybookInputField);
	        this.validationError = source["validationError"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PlaybookInspection {
	    id?: string;
	    name: string;
	    description?: string;
	    createdAt?: number;
	    steps: PlaybookStepInspection[];
	    inputs: PlaybookInputField[];
	    dependencies: PlaybookDependency[];
	    valid: boolean;
	    available: boolean;
	    ready: boolean;
	    requiresPrivilege: boolean;
	    offensive: boolean;
	    errors: string[];
	
	    static createFrom(source: any = {}) {
	        return new PlaybookInspection(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.description = source["description"];
	        this.createdAt = source["createdAt"];
	        this.steps = this.convertValues(source["steps"], PlaybookStepInspection);
	        this.inputs = this.convertValues(source["inputs"], PlaybookInputField);
	        this.dependencies = this.convertValues(source["dependencies"], PlaybookDependency);
	        this.valid = source["valid"];
	        this.available = source["available"];
	        this.ready = source["ready"];
	        this.requiresPrivilege = source["requiresPrivilege"];
	        this.offensive = source["offensive"];
	        this.errors = source["errors"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PlaybookRunView {
	    playbookId: string;
	    projectId: string;
	    convId: string;
	    runId: string;
	    steps: number;
	
	    static createFrom(source: any = {}) {
	        return new PlaybookRunView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.playbookId = source["playbookId"];
	        this.projectId = source["projectId"];
	        this.convId = source["convId"];
	        this.runId = source["runId"];
	        this.steps = source["steps"];
	    }
	}
	
	
	export class ProviderUsage {
	    requests?: number;
	    creditsUsed?: number;
	    tokensIn?: number;
	    tokensOut?: number;
	
	    static createFrom(source: any = {}) {
	        return new ProviderUsage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.requests = source["requests"];
	        this.creditsUsed = source["creditsUsed"];
	        this.tokensIn = source["tokensIn"];
	        this.tokensOut = source["tokensOut"];
	    }
	}
	export class ProviderAccount {
	    id?: string;
	    creditBalance?: number;
	    usage?: ProviderUsage;
	
	    static createFrom(source: any = {}) {
	        return new ProviderAccount(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.creditBalance = source["creditBalance"];
	        this.usage = this.convertValues(source["usage"], ProviderUsage);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ProviderActivationOptions {
	    confirmationToken?: string;
	
	    static createFrom(source: any = {}) {
	        return new ProviderActivationOptions(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.confirmationToken = source["confirmationToken"];
	    }
	}
	export class ProviderActivationResult {
	    outcome: string;
	    provider: providerapi.CustomProvider;
	    model: string;
	    verified: boolean;
	    verification: string;
	    failureKind?: string;
	    error?: string;
	    confirmationToken?: string;
	    models?: string[];
	
	    static createFrom(source: any = {}) {
	        return new ProviderActivationResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.outcome = source["outcome"];
	        this.provider = this.convertValues(source["provider"], providerapi.CustomProvider);
	        this.model = source["model"];
	        this.verified = source["verified"];
	        this.verification = source["verification"];
	        this.failureKind = source["failureKind"];
	        this.error = source["error"];
	        this.confirmationToken = source["confirmationToken"];
	        this.models = source["models"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ProviderInfo {
	    protocol?: string;
	    baseUrl: string;
	    model: string;
	    hasKey: boolean;
	    keyMask?: string;
	    fromEnv?: boolean;
	    models?: string[];
	    imageInput?: string;
	    reasoningEfforts: string[];
	    custom?: boolean;
	    customName?: string;
	    verification: string;
	
	    static createFrom(source: any = {}) {
	        return new ProviderInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.protocol = source["protocol"];
	        this.baseUrl = source["baseUrl"];
	        this.model = source["model"];
	        this.hasKey = source["hasKey"];
	        this.keyMask = source["keyMask"];
	        this.fromEnv = source["fromEnv"];
	        this.models = source["models"];
	        this.imageInput = source["imageInput"];
	        this.reasoningEfforts = source["reasoningEfforts"];
	        this.custom = source["custom"];
	        this.customName = source["customName"];
	        this.verification = source["verification"];
	    }
	}
	export class ProviderTestResult {
	    ok: boolean;
	    latencyMs: number;
	    error?: string;
	    failureKind?: string;
	    httpStatus?: number;
	    verification?: string;
	
	    static createFrom(source: any = {}) {
	        return new ProviderTestResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.latencyMs = source["latencyMs"];
	        this.error = source["error"];
	        this.failureKind = source["failureKind"];
	        this.httpStatus = source["httpStatus"];
	        this.verification = source["verification"];
	    }
	}
	
	export class ReportListItem {
	    id: string;
	    projectId: string;
	    path: string;
	    file: string;
	    createdAt: number;
	    taskCount: number;
	
	    static createFrom(source: any = {}) {
	        return new ReportListItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.projectId = source["projectId"];
	        this.path = source["path"];
	        this.file = source["file"];
	        this.createdAt = source["createdAt"];
	        this.taskCount = source["taskCount"];
	    }
	}
	export class ResultPage {
	    rows: store.ResultRow[];
	    total: number;
	
	    static createFrom(source: any = {}) {
	        return new ResultPage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.rows = this.convertValues(source["rows"], store.ResultRow);
	        this.total = source["total"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class RunGateSummary {
	    taskId: string;
	    tool: string;
	    level: string;
	    reason?: string;
	    subject?: string;
	    decision?: string;
	    status: string;
	
	    static createFrom(source: any = {}) {
	        return new RunGateSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.taskId = source["taskId"];
	        this.tool = source["tool"];
	        this.level = source["level"];
	        this.reason = source["reason"];
	        this.subject = source["subject"];
	        this.decision = source["decision"];
	        this.status = source["status"];
	    }
	}
	export class RunTaskSummary {
	    id: string;
	    tool: string;
	    toolVersion: string;
	    status: string;
	    failReason?: string;
	    conversationId?: string;
	    runId?: string;
	    createdAt: number;
	    startedAt?: number;
	    finishedAt?: number;
	    gateLevel?: string;
	    gateReason?: string;
	    gateSubject?: string;
	    gateDecision?: string;
	
	    static createFrom(source: any = {}) {
	        return new RunTaskSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.tool = source["tool"];
	        this.toolVersion = source["toolVersion"];
	        this.status = source["status"];
	        this.failReason = source["failReason"];
	        this.conversationId = source["conversationId"];
	        this.runId = source["runId"];
	        this.createdAt = source["createdAt"];
	        this.startedAt = source["startedAt"];
	        this.finishedAt = source["finishedAt"];
	        this.gateLevel = source["gateLevel"];
	        this.gateReason = source["gateReason"];
	        this.gateSubject = source["gateSubject"];
	        this.gateDecision = source["gateDecision"];
	    }
	}
	export class RunDetailView {
	    run: store.Run;
	    projectName?: string;
	    conversationTitle?: string;
	    events: store.RunEvent[];
	    tasks: RunTaskSummary[];
	    agents: store.Agent[];
	    gates: RunGateSummary[];
	    parent?: store.Run;
	    children: store.Run[];
	    taskCount: number;
	    activeTaskCount: number;
	    agentCount: number;
	    activeAgentCount: number;
	
	    static createFrom(source: any = {}) {
	        return new RunDetailView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.run = this.convertValues(source["run"], store.Run);
	        this.projectName = source["projectName"];
	        this.conversationTitle = source["conversationTitle"];
	        this.events = this.convertValues(source["events"], store.RunEvent);
	        this.tasks = this.convertValues(source["tasks"], RunTaskSummary);
	        this.agents = this.convertValues(source["agents"], store.Agent);
	        this.gates = this.convertValues(source["gates"], RunGateSummary);
	        this.parent = this.convertValues(source["parent"], store.Run);
	        this.children = this.convertValues(source["children"], store.Run);
	        this.taskCount = source["taskCount"];
	        this.activeTaskCount = source["activeTaskCount"];
	        this.agentCount = source["agentCount"];
	        this.activeAgentCount = source["activeAgentCount"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class RunFilter {
	    projectId?: string;
	    status?: string;
	    trigger?: string;
	    query?: string;
	    limit?: number;
	
	    static createFrom(source: any = {}) {
	        return new RunFilter(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.projectId = source["projectId"];
	        this.status = source["status"];
	        this.trigger = source["trigger"];
	        this.query = source["query"];
	        this.limit = source["limit"];
	    }
	}
	
	export class RunSummary {
	    id: string;
	    conversationId?: string;
	    projectId?: string;
	    trigger: string;
	    parentRunId?: string;
	    initiatingMessageId?: string;
	    playbookId?: string;
	    resumedTaskId?: string;
	    status: string;
	    pendingGateCount: number;
	    errorKind?: string;
	    outcomeJson?: string;
	    createdAt: number;
	    startedAt?: number;
	    finishedAt?: number;
	    projectName?: string;
	    conversationTitle?: string;
	    taskCount: number;
	    activeTaskCount: number;
	    agentCount: number;
	    activeAgentCount: number;
	
	    static createFrom(source: any = {}) {
	        return new RunSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.conversationId = source["conversationId"];
	        this.projectId = source["projectId"];
	        this.trigger = source["trigger"];
	        this.parentRunId = source["parentRunId"];
	        this.initiatingMessageId = source["initiatingMessageId"];
	        this.playbookId = source["playbookId"];
	        this.resumedTaskId = source["resumedTaskId"];
	        this.status = source["status"];
	        this.pendingGateCount = source["pendingGateCount"];
	        this.errorKind = source["errorKind"];
	        this.outcomeJson = source["outcomeJson"];
	        this.createdAt = source["createdAt"];
	        this.startedAt = source["startedAt"];
	        this.finishedAt = source["finishedAt"];
	        this.projectName = source["projectName"];
	        this.conversationTitle = source["conversationTitle"];
	        this.taskCount = source["taskCount"];
	        this.activeTaskCount = source["activeTaskCount"];
	        this.agentCount = source["agentCount"];
	        this.activeAgentCount = source["activeAgentCount"];
	    }
	}
	
	
	
	export class ScopeTargetStatus {
	    target: string;
	    status: string;
	    inScope: boolean;
	    excluded: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ScopeTargetStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.target = source["target"];
	        this.status = source["status"];
	        this.inScope = source["inScope"];
	        this.excluded = source["excluded"];
	    }
	}
	export class ScopeEvaluateResult {
	    projectId: string;
	    scopeLoaded: boolean;
	    targets: ScopeTargetStatus[];
	
	    static createFrom(source: any = {}) {
	        return new ScopeEvaluateResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.projectId = source["projectId"];
	        this.scopeLoaded = source["scopeLoaded"];
	        this.targets = this.convertValues(source["targets"], ScopeTargetStatus);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class SkillInfo {
	    name: string;
	    description: string;
	    source: string;
	    path: string;
	    enabled: boolean;
	    loadCount: number;
	
	    static createFrom(source: any = {}) {
	        return new SkillInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.description = source["description"];
	        this.source = source["source"];
	        this.path = source["path"];
	        this.enabled = source["enabled"];
	        this.loadCount = source["loadCount"];
	    }
	}
	
	export class ToolInfo {
	    name: string;
	    version: string;
	    category: string;
	    kind: string;
	    description: string;
	    params: registry.Param[];
	    maxTargets: number;
	    mitreId?: string;
	    mitreName?: string;
	    tactic?: string;
	    tacticRank: number;
	    offensive: boolean;
	    binaries?: string[];
	    requiresPrivilege: boolean;
	    riskLevel?: string;
	    inputKind?: string;
	    chainStates?: string[];
	    scopeOmit?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ToolInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.version = source["version"];
	        this.category = source["category"];
	        this.kind = source["kind"];
	        this.description = source["description"];
	        this.params = this.convertValues(source["params"], registry.Param);
	        this.maxTargets = source["maxTargets"];
	        this.mitreId = source["mitreId"];
	        this.mitreName = source["mitreName"];
	        this.tactic = source["tactic"];
	        this.tacticRank = source["tacticRank"];
	        this.offensive = source["offensive"];
	        this.binaries = source["binaries"];
	        this.requiresPrivilege = source["requiresPrivilege"];
	        this.riskLevel = source["riskLevel"];
	        this.inputKind = source["inputKind"];
	        this.chainStates = source["chainStates"];
	        this.scopeOmit = source["scopeOmit"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class TrafficSummary {
	    id: string;
	    conversationId?: string;
	    source: string;
	    method: string;
	    url: string;
	    host: string;
	    scheme?: string;
	    respStatus?: number;
	    durationMs?: number;
	    startedAt: number;
	    hasReqBody: boolean;
	    hasRespBody: boolean;
	    reqBodySha256?: string;
	    respBodySha256?: string;
	
	    static createFrom(source: any = {}) {
	        return new TrafficSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.conversationId = source["conversationId"];
	        this.source = source["source"];
	        this.method = source["method"];
	        this.url = source["url"];
	        this.host = source["host"];
	        this.scheme = source["scheme"];
	        this.respStatus = source["respStatus"];
	        this.durationMs = source["durationMs"];
	        this.startedAt = source["startedAt"];
	        this.hasReqBody = source["hasReqBody"];
	        this.hasRespBody = source["hasRespBody"];
	        this.reqBodySha256 = source["reqBodySha256"];
	        this.respBodySha256 = source["respBodySha256"];
	    }
	}
	export class WorkbenchArtifact {
	    id: string;
	    taskId: string;
	    name: string;
	    path?: string;
	    kind: string;
	    sizeBytes: number;
	    entries?: number;
	    createdAt: number;
	    projectId: string;
	    tool?: string;
	    taskStatus?: string;
	    runId?: string;
	    conversationId?: string;
	    readable: boolean;
	    unavailable?: string;
	
	    static createFrom(source: any = {}) {
	        return new WorkbenchArtifact(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.taskId = source["taskId"];
	        this.name = source["name"];
	        this.path = source["path"];
	        this.kind = source["kind"];
	        this.sizeBytes = source["sizeBytes"];
	        this.entries = source["entries"];
	        this.createdAt = source["createdAt"];
	        this.projectId = source["projectId"];
	        this.tool = source["tool"];
	        this.taskStatus = source["taskStatus"];
	        this.runId = source["runId"];
	        this.conversationId = source["conversationId"];
	        this.readable = source["readable"];
	        this.unavailable = source["unavailable"];
	    }
	}
	export class WorkbenchFileEntry {
	    name: string;
	    path: string;
	    isDir: boolean;
	    sizeBytes: number;
	    modTime: number;
	
	    static createFrom(source: any = {}) {
	        return new WorkbenchFileEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.path = source["path"];
	        this.isDir = source["isDir"];
	        this.sizeBytes = source["sizeBytes"];
	        this.modTime = source["modTime"];
	    }
	}
	export class WorkbenchFileList {
	    projectId: string;
	    path: string;
	    entries: WorkbenchFileEntry[];
	    truncated?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new WorkbenchFileList(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.projectId = source["projectId"];
	        this.path = source["path"];
	        this.entries = this.convertValues(source["entries"], WorkbenchFileEntry);
	        this.truncated = source["truncated"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class WorkbenchFilePreview {
	    projectId: string;
	    path: string;
	    name: string;
	    sizeBytes: number;
	    modTime: number;
	    kind: string;
	    content?: string;
	    dataUrl?: string;
	    hex?: HexRow[];
	    truncated?: boolean;
	    message?: string;
	
	    static createFrom(source: any = {}) {
	        return new WorkbenchFilePreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.projectId = source["projectId"];
	        this.path = source["path"];
	        this.name = source["name"];
	        this.sizeBytes = source["sizeBytes"];
	        this.modTime = source["modTime"];
	        this.kind = source["kind"];
	        this.content = source["content"];
	        this.dataUrl = source["dataUrl"];
	        this.hex = this.convertValues(source["hex"], HexRow);
	        this.truncated = source["truncated"];
	        this.message = source["message"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class WorkbenchTaskContext {
	    id: string;
	    tool: string;
	    status: string;
	    runId?: string;
	    conversationId?: string;
	    createdAt: number;
	    startedAt?: number;
	    finishedAt?: number;
	    failReason?: string;
	    projectId: string;
	    params?: Record<string, any>;
	    counters?: Record<string, number>;
	
	    static createFrom(source: any = {}) {
	        return new WorkbenchTaskContext(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.tool = source["tool"];
	        this.status = source["status"];
	        this.runId = source["runId"];
	        this.conversationId = source["conversationId"];
	        this.createdAt = source["createdAt"];
	        this.startedAt = source["startedAt"];
	        this.finishedAt = source["finishedAt"];
	        this.failReason = source["failReason"];
	        this.projectId = source["projectId"];
	        this.params = source["params"];
	        this.counters = source["counters"];
	    }
	}
	export class WorkbenchTaskSummary {
	    id: string;
	    tool: string;
	    status: string;
	    runId?: string;
	    conversationId?: string;
	    createdAt: number;
	    startedAt?: number;
	    finishedAt?: number;
	    failReason?: string;
	
	    static createFrom(source: any = {}) {
	        return new WorkbenchTaskSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.tool = source["tool"];
	        this.status = source["status"];
	        this.runId = source["runId"];
	        this.conversationId = source["conversationId"];
	        this.createdAt = source["createdAt"];
	        this.startedAt = source["startedAt"];
	        this.finishedAt = source["finishedAt"];
	        this.failReason = source["failReason"];
	    }
	}
	export class WorkspaceEntry {
	    id: string;
	    name: string;
	    path: string;
	
	    static createFrom(source: any = {}) {
	        return new WorkspaceEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.path = source["path"];
	    }
	}
	export class WorkspaceInfo {
	    path: string;
	    dbSizeBytes: number;
	
	    static createFrom(source: any = {}) {
	        return new WorkspaceInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.dbSizeBytes = source["dbSizeBytes"];
	    }
	}

}

export namespace mcp {
	
	export class ServerConfig {
	    name: string;
	    transport?: string;
	    command: string;
	    args?: string[];
	    env?: Record<string, string>;
	    url?: string;
	    headers?: Record<string, string>;
	    enabled: boolean;
	    preset?: string;
	    timeout_s?: number;
	    risk?: Record<string, string>;
	    allowed_tools?: string[];
	
	    static createFrom(source: any = {}) {
	        return new ServerConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.transport = source["transport"];
	        this.command = source["command"];
	        this.args = source["args"];
	        this.env = source["env"];
	        this.url = source["url"];
	        this.headers = source["headers"];
	        this.enabled = source["enabled"];
	        this.preset = source["preset"];
	        this.timeout_s = source["timeout_s"];
	        this.risk = source["risk"];
	        this.allowed_tools = source["allowed_tools"];
	    }
	}
	export class ImportResult {
	    candidates: ServerConfig[];
	    skipped?: string[];
	
	    static createFrom(source: any = {}) {
	        return new ImportResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.candidates = this.convertValues(source["candidates"], ServerConfig);
	        this.skipped = source["skipped"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MCPPromptArg {
	    name: string;
	    description?: string;
	    required?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new MCPPromptArg(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.description = source["description"];
	        this.required = source["required"];
	    }
	}
	export class MCPPrompt {
	    server: string;
	    name: string;
	    title?: string;
	    description?: string;
	    arguments?: MCPPromptArg[];
	
	    static createFrom(source: any = {}) {
	        return new MCPPrompt(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.server = source["server"];
	        this.name = source["name"];
	        this.title = source["title"];
	        this.description = source["description"];
	        this.arguments = this.convertValues(source["arguments"], MCPPromptArg);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class MCPResource {
	    server: string;
	    uri: string;
	    name: string;
	    title?: string;
	    description?: string;
	    mime_type?: string;
	    size?: number;
	
	    static createFrom(source: any = {}) {
	        return new MCPResource(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.server = source["server"];
	        this.uri = source["uri"];
	        this.name = source["name"];
	        this.title = source["title"];
	        this.description = source["description"];
	        this.mime_type = source["mime_type"];
	        this.size = source["size"];
	    }
	}
	export class Preset {
	    id: string;
	    title: string;
	    description: string;
	    category: string;
	    requires: string;
	    docs?: string;
	    server: ServerConfig;
	
	    static createFrom(source: any = {}) {
	        return new Preset(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.description = source["description"];
	        this.category = source["category"];
	        this.requires = source["requires"];
	        this.docs = source["docs"];
	        this.server = this.convertValues(source["server"], ServerConfig);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class ServerDiag {
	    name: string;
	    transport: string;
	    target: string;
	    lastError?: string;
	    stderr?: string;
	    toolCount: number;
	    connected: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ServerDiag(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.transport = source["transport"];
	        this.target = source["target"];
	        this.lastError = source["lastError"];
	        this.stderr = source["stderr"];
	        this.toolCount = source["toolCount"];
	        this.connected = source["connected"];
	    }
	}
	export class ServerStatus {
	    name: string;
	    enabled: boolean;
	    tool_count: number;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new ServerStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.enabled = source["enabled"];
	        this.tool_count = source["tool_count"];
	        this.error = source["error"];
	    }
	}
	export class ServerToolInfo {
	    name: string;
	    fullName: string;
	    risk: string;
	    origin?: string;
	    allowed: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ServerToolInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.fullName = source["fullName"];
	        this.risk = source["risk"];
	        this.origin = source["origin"];
	        this.allowed = source["allowed"];
	    }
	}

}

export namespace programs {
	
	export class AuthProfile {
	    alias: string;
	    kind: string;
	    name?: string;
	    value: string;
	
	    static createFrom(source: any = {}) {
	        return new AuthProfile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.alias = source["alias"];
	        this.kind = source["kind"];
	        this.name = source["name"];
	        this.value = source["value"];
	    }
	}
	export class ScopeChange {
	    kind: string;
	    value: string;
	    field: string;
	    from: string;
	    to: string;
	
	    static createFrom(source: any = {}) {
	        return new ScopeChange(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.value = source["value"];
	        this.field = source["field"];
	        this.from = source["from"];
	        this.to = source["to"];
	    }
	}
	export class ScopeEntry {
	    id: string;
	    kind: string;
	    value: string;
	    bounty?: boolean;
	    excluded?: boolean;
	    maxSeverity?: string;
	    instruction?: string;
	    source?: string;
	
	    static createFrom(source: any = {}) {
	        return new ScopeEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.kind = source["kind"];
	        this.value = source["value"];
	        this.bounty = source["bounty"];
	        this.excluded = source["excluded"];
	        this.maxSeverity = source["maxSeverity"];
	        this.instruction = source["instruction"];
	        this.source = source["source"];
	    }
	}
	export class DeltaScope {
	    added?: ScopeEntry[];
	    removed?: ScopeEntry[];
	    changed?: ScopeChange[];
	    at: number;
	
	    static createFrom(source: any = {}) {
	        return new DeltaScope(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.added = this.convertValues(source["added"], ScopeEntry);
	        this.removed = this.convertValues(source["removed"], ScopeEntry);
	        this.changed = this.convertValues(source["changed"], ScopeChange);
	        this.at = source["at"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class ScopeConfig {
	    guard: boolean;
	    bugHunting?: string;
	    platform?: string;
	    handle?: string;
	    name?: string;
	    policyUrl?: string;
	    syncedAt?: number;
	    entries: ScopeEntry[];
	    watch?: boolean;
	    watchIntervalS?: number;
	    lastCheckAt?: number;
	    lastDelta?: DeltaScope;
	
	    static createFrom(source: any = {}) {
	        return new ScopeConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.guard = source["guard"];
	        this.bugHunting = source["bugHunting"];
	        this.platform = source["platform"];
	        this.handle = source["handle"];
	        this.name = source["name"];
	        this.policyUrl = source["policyUrl"];
	        this.syncedAt = source["syncedAt"];
	        this.entries = this.convertValues(source["entries"], ScopeEntry);
	        this.watch = source["watch"];
	        this.watchIntervalS = source["watchIntervalS"];
	        this.lastCheckAt = source["lastCheckAt"];
	        this.lastDelta = this.convertValues(source["lastDelta"], DeltaScope);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace providerapi {
	
	export class CustomProvider {
	    protocol?: string;
	    id: string;
	    name: string;
	    baseUrl: string;
	    apiKey: string;
	    model: string;
	    clearApiKey?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new CustomProvider(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.protocol = source["protocol"];
	        this.id = source["id"];
	        this.name = source["name"];
	        this.baseUrl = source["baseUrl"];
	        this.apiKey = source["apiKey"];
	        this.model = source["model"];
	        this.clearApiKey = source["clearApiKey"];
	    }
	}
	export class CustomProviderIssue {
	    index: number;
	    id?: string;
	    name?: string;
	    baseUrl?: string;
	    model?: string;
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new CustomProviderIssue(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.index = source["index"];
	        this.id = source["id"];
	        this.name = source["name"];
	        this.baseUrl = source["baseUrl"];
	        this.model = source["model"];
	        this.error = source["error"];
	    }
	}
	export class ProviderPreset {
	    id: string;
	    name: string;
	    baseUrl: string;
	    docs?: string;
	    defaultModel?: string;
	    description?: string;
	    keyOptional?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ProviderPreset(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.baseUrl = source["baseUrl"];
	        this.docs = source["docs"];
	        this.defaultModel = source["defaultModel"];
	        this.description = source["description"];
	        this.keyOptional = source["keyOptional"];
	    }
	}

}

export namespace registry {
	
	export class ArtifactRef {
	    name: string;
	    kind: string;
	    entries?: number;
	    sizeBytes?: number;
	
	    static createFrom(source: any = {}) {
	        return new ArtifactRef(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.kind = source["kind"];
	        this.entries = source["entries"];
	        this.sizeBytes = source["sizeBytes"];
	    }
	}
	export class Param {
	    name: string;
	    type: string;
	    required: boolean;
	    default?: any;
	    description: string;
	    enum?: string[];
	    min?: number;
	    max?: number;
	    schema?: Record<string, any>;
	
	    static createFrom(source: any = {}) {
	        return new Param(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.type = source["type"];
	        this.required = source["required"];
	        this.default = source["default"];
	        this.description = source["description"];
	        this.enum = source["enum"];
	        this.min = source["min"];
	        this.max = source["max"];
	        this.schema = source["schema"];
	    }
	}
	export class SummarySpec {
	    tool: string;
	    status: string;
	    counters: Record<string, number>;
	    samples?: string[];
	    notes?: string[];
	    fields?: Record<string, any>;
	
	    static createFrom(source: any = {}) {
	        return new SummarySpec(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.tool = source["tool"];
	        this.status = source["status"];
	        this.counters = source["counters"];
	        this.samples = source["samples"];
	        this.notes = source["notes"];
	        this.fields = source["fields"];
	    }
	}

}

export namespace report {
	
	export class StateDelta {
	    state: string;
	    from: number;
	    to: number;
	    delta: number;
	
	    static createFrom(source: any = {}) {
	        return new StateDelta(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.state = source["state"];
	        this.from = source["from"];
	        this.to = source["to"];
	        this.delta = source["delta"];
	    }
	}
	export class CounterDelta {
	    key: string;
	    from: number;
	    to: number;
	    delta: number;
	
	    static createFrom(source: any = {}) {
	        return new CounterDelta(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.from = source["from"];
	        this.to = source["to"];
	        this.delta = source["delta"];
	    }
	}
	export class DetectionTransition {
	    technique: string;
	    name?: string;
	    from: string;
	    to: string;
	
	    static createFrom(source: any = {}) {
	        return new DetectionTransition(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.technique = source["technique"];
	        this.name = source["name"];
	        this.from = source["from"];
	        this.to = source["to"];
	    }
	}
	export class TechniqueSnapshot {
	    id: string;
	    name?: string;
	    detection?: string;
	    tasks: number;
	    tools?: string[];
	
	    static createFrom(source: any = {}) {
	        return new TechniqueSnapshot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.detection = source["detection"];
	        this.tasks = source["tasks"];
	        this.tools = source["tools"];
	    }
	}
	export class TaskDelta {
	    id: string;
	    tool: string;
	    status: string;
	    detection?: string;
	    createdAt?: number;
	
	    static createFrom(source: any = {}) {
	        return new TaskDelta(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.tool = source["tool"];
	        this.status = source["status"];
	        this.detection = source["detection"];
	        this.createdAt = source["createdAt"];
	    }
	}
	export class Coverage {
	    total: number;
	    rated: number;
	    detected: number;
	
	    static createFrom(source: any = {}) {
	        return new Coverage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.total = source["total"];
	        this.rated = source["rated"];
	        this.detected = source["detected"];
	    }
	}
	export class ReportMeta {
	    id: string;
	    path: string;
	    createdAt: number;
	    taskCount: number;
	
	    static createFrom(source: any = {}) {
	        return new ReportMeta(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.path = source["path"];
	        this.createdAt = source["createdAt"];
	        this.taskCount = source["taskCount"];
	    }
	}
	export class Comparison {
	    from: ReportMeta;
	    to: ReportMeta;
	    fromCoverage: Coverage;
	    toCoverage: Coverage;
	    tasksAdded: TaskDelta[];
	    tasksRemoved: TaskDelta[];
	    techniquesGained: TechniqueSnapshot[];
	    techniquesLost: TechniqueSnapshot[];
	    transitions: DetectionTransition[];
	    counterDeltas: CounterDelta[];
	    stateDeltas: StateDelta[];
	
	    static createFrom(source: any = {}) {
	        return new Comparison(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.from = this.convertValues(source["from"], ReportMeta);
	        this.to = this.convertValues(source["to"], ReportMeta);
	        this.fromCoverage = this.convertValues(source["fromCoverage"], Coverage);
	        this.toCoverage = this.convertValues(source["toCoverage"], Coverage);
	        this.tasksAdded = this.convertValues(source["tasksAdded"], TaskDelta);
	        this.tasksRemoved = this.convertValues(source["tasksRemoved"], TaskDelta);
	        this.techniquesGained = this.convertValues(source["techniquesGained"], TechniqueSnapshot);
	        this.techniquesLost = this.convertValues(source["techniquesLost"], TechniqueSnapshot);
	        this.transitions = this.convertValues(source["transitions"], DetectionTransition);
	        this.counterDeltas = this.convertValues(source["counterDeltas"], CounterDelta);
	        this.stateDeltas = this.convertValues(source["stateDeltas"], StateDelta);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	
	
	
	

}

export namespace store {
	
	export class Agent {
	    id: string;
	    conversationId: string;
	    runId?: string;
	    parentId?: string;
	    role: string;
	    objective: string;
	    status: string;
	    createdAt: number;
	    finishedAt?: number;
	    result?: string;
	    failReason?: string;
	
	    static createFrom(source: any = {}) {
	        return new Agent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.conversationId = source["conversationId"];
	        this.runId = source["runId"];
	        this.parentId = source["parentId"];
	        this.role = source["role"];
	        this.objective = source["objective"];
	        this.status = source["status"];
	        this.createdAt = source["createdAt"];
	        this.finishedAt = source["finishedAt"];
	        this.result = source["result"];
	        this.failReason = source["failReason"];
	    }
	}
	export class Artifact {
	    id: string;
	    taskId: string;
	    name: string;
	    path: string;
	    kind: string;
	    sizeBytes: number;
	    entries?: number;
	    createdAt: number;
	
	    static createFrom(source: any = {}) {
	        return new Artifact(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.taskId = source["taskId"];
	        this.name = source["name"];
	        this.path = source["path"];
	        this.kind = source["kind"];
	        this.sizeBytes = source["sizeBytes"];
	        this.entries = source["entries"];
	        this.createdAt = source["createdAt"];
	    }
	}
	export class Asset {
	    id: string;
	    projectId: string;
	    kind: string;
	    value: string;
	    host?: string;
	    ip?: string;
	    service?: string;
	    tech?: string;
	    firstSeen: number;
	    lastSeen: number;
	    metaJson?: string;
	
	    static createFrom(source: any = {}) {
	        return new Asset(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.projectId = source["projectId"];
	        this.kind = source["kind"];
	        this.value = source["value"];
	        this.host = source["host"];
	        this.ip = source["ip"];
	        this.service = source["service"];
	        this.tech = source["tech"];
	        this.firstSeen = source["firstSeen"];
	        this.lastSeen = source["lastSeen"];
	        this.metaJson = source["metaJson"];
	    }
	}
	export class AssetObservation {
	    id: string;
	    projectId: string;
	    assetId: string;
	    taskId?: string;
	    conversationId?: string;
	    sourceTool?: string;
	    observedAt: number;
	    detail?: string;
	
	    static createFrom(source: any = {}) {
	        return new AssetObservation(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.projectId = source["projectId"];
	        this.assetId = source["assetId"];
	        this.taskId = source["taskId"];
	        this.conversationId = source["conversationId"];
	        this.sourceTool = source["sourceTool"];
	        this.observedAt = source["observedAt"];
	        this.detail = source["detail"];
	    }
	}
	export class AttachmentReceipt {
	    id: string;
	    name: string;
	    sizeBytes: number;
	    folder?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AttachmentReceipt(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.sizeBytes = source["sizeBytes"];
	        this.folder = source["folder"];
	    }
	}
	export class Conversation {
	    id: string;
	    title: string;
	    createdAt: number;
	    updatedAt: number;
	    workspaceId: string;
	    ephemeral?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Conversation(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	        this.workspaceId = source["workspaceId"];
	        this.ephemeral = source["ephemeral"];
	    }
	}
	export class CoverageEntry {
	    id: string;
	    projectId: string;
	    asset: string;
	    technique: string;
	    status: string;
	    note?: string;
	    sourceTool?: string;
	    taskId?: string;
	    createdAt: number;
	    updatedAt: number;
	
	    static createFrom(source: any = {}) {
	        return new CoverageEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.projectId = source["projectId"];
	        this.asset = source["asset"];
	        this.technique = source["technique"];
	        this.status = source["status"];
	        this.note = source["note"];
	        this.sourceTool = source["sourceTool"];
	        this.taskId = source["taskId"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	    }
	}
	export class EngagementTarget {
	    target: string;
	    open: number;
	    findings: number;
	
	    static createFrom(source: any = {}) {
	        return new EngagementTarget(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.target = source["target"];
	        this.open = source["open"];
	        this.findings = source["findings"];
	    }
	}
	export class EngagementSummary {
	    tasks: number;
	    failed: number;
	    running: number;
	    targets: number;
	    openPorts: number;
	    rows: number;
	    findings: number;
	    severity: Record<string, number>;
	    topTargets: EngagementTarget[];
	    firstAt: number;
	    lastAt: number;
	
	    static createFrom(source: any = {}) {
	        return new EngagementSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.tasks = source["tasks"];
	        this.failed = source["failed"];
	        this.running = source["running"];
	        this.targets = source["targets"];
	        this.openPorts = source["openPorts"];
	        this.rows = source["rows"];
	        this.findings = source["findings"];
	        this.severity = source["severity"];
	        this.topTargets = this.convertValues(source["topTargets"], EngagementTarget);
	        this.firstAt = source["firstAt"];
	        this.lastAt = source["lastAt"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class Finding {
	    id: string;
	    projectId: string;
	    conversationId?: string;
	    taskSeq?: number;
	    title: string;
	    severity: string;
	    cvssVector?: string;
	    vrtId?: string;
	    cwe?: string;
	    asset: string;
	    assetId?: string;
	    platform?: string;
	    bodyMd: string;
	    remediationMd?: string;
	    evidence: string;
	    sourceTool?: string;
	    confidence?: string;
	    affectedAssetIds?: string[];
	    state: string;
	    submittedAt?: number;
	    platformReportUrl?: string;
	    platformReportId?: string;
	    bountyAmount?: number;
	    currency?: string;
	    resolvedAt?: number;
	    createdAt: number;
	    updatedAt: number;
	
	    static createFrom(source: any = {}) {
	        return new Finding(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.projectId = source["projectId"];
	        this.conversationId = source["conversationId"];
	        this.taskSeq = source["taskSeq"];
	        this.title = source["title"];
	        this.severity = source["severity"];
	        this.cvssVector = source["cvssVector"];
	        this.vrtId = source["vrtId"];
	        this.cwe = source["cwe"];
	        this.asset = source["asset"];
	        this.assetId = source["assetId"];
	        this.platform = source["platform"];
	        this.bodyMd = source["bodyMd"];
	        this.remediationMd = source["remediationMd"];
	        this.evidence = source["evidence"];
	        this.sourceTool = source["sourceTool"];
	        this.confidence = source["confidence"];
	        this.affectedAssetIds = source["affectedAssetIds"];
	        this.state = source["state"];
	        this.submittedAt = source["submittedAt"];
	        this.platformReportUrl = source["platformReportUrl"];
	        this.platformReportId = source["platformReportId"];
	        this.bountyAmount = source["bountyAmount"];
	        this.currency = source["currency"];
	        this.resolvedAt = source["resolvedAt"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	    }
	}
	export class FindingEvent {
	    findingId: string;
	    fromState: string;
	    toState: string;
	    at: number;
	
	    static createFrom(source: any = {}) {
	        return new FindingEvent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.findingId = source["findingId"];
	        this.fromState = source["fromState"];
	        this.toState = source["toState"];
	        this.at = source["at"];
	    }
	}
	export class FindingRetest {
	    id: string;
	    findingId: string;
	    projectId: string;
	    taskId?: string;
	    tool?: string;
	    result: string;
	    note?: string;
	    at: number;
	
	    static createFrom(source: any = {}) {
	        return new FindingRetest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.findingId = source["findingId"];
	        this.projectId = source["projectId"];
	        this.taskId = source["taskId"];
	        this.tool = source["tool"];
	        this.result = source["result"];
	        this.note = source["note"];
	        this.at = source["at"];
	    }
	}
	export class LogRow {
	    seq: number;
	    ts: number;
	    level: string;
	    msg: string;
	
	    static createFrom(source: any = {}) {
	        return new LogRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.seq = source["seq"];
	        this.ts = source["ts"];
	        this.level = source["level"];
	        this.msg = source["msg"];
	    }
	}
	export class ToolResultRecord {
	    id: string;
	    status: string;
	    taskId?: string;
	    summary?: number[];
	    artifacts?: Artifact[];
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new ToolResultRecord(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.status = source["status"];
	        this.taskId = source["taskId"];
	        this.summary = source["summary"];
	        this.artifacts = this.convertValues(source["artifacts"], Artifact);
	        this.error = source["error"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ToolCallRecord {
	    id: string;
	    name: string;
	    args?: Record<string, any>;
	    leadText?: string;
	
	    static createFrom(source: any = {}) {
	        return new ToolCallRecord(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.args = source["args"];
	        this.leadText = source["leadText"];
	    }
	}
	export class MessageInput {
	    id: string;
	    name: string;
	    kind: string;
	    text?: string;
	    truncated?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new MessageInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.kind = source["kind"];
	        this.text = source["text"];
	        this.truncated = source["truncated"];
	    }
	}
	export class Message {
	    id: string;
	    conversationId: string;
	    submissionId?: string;
	    submissionState?: string;
	    responseState?: string;
	    inputs?: MessageInput[];
	    runId?: string;
	    role: string;
	    content: string;
	    reasoning?: string;
	    toolCalls?: ToolCallRecord[];
	    toolResults?: ToolResultRecord[];
	    attachments?: string[];
	    errorKind?: string;
	    createdAt: number;
	
	    static createFrom(source: any = {}) {
	        return new Message(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.conversationId = source["conversationId"];
	        this.submissionId = source["submissionId"];
	        this.submissionState = source["submissionState"];
	        this.responseState = source["responseState"];
	        this.inputs = this.convertValues(source["inputs"], MessageInput);
	        this.runId = source["runId"];
	        this.role = source["role"];
	        this.content = source["content"];
	        this.reasoning = source["reasoning"];
	        this.toolCalls = this.convertValues(source["toolCalls"], ToolCallRecord);
	        this.toolResults = this.convertValues(source["toolResults"], ToolResultRecord);
	        this.attachments = source["attachments"];
	        this.errorKind = source["errorKind"];
	        this.createdAt = source["createdAt"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class ResultRow {
	    seq: number;
	    target: string;
	    port?: number;
	    state: string;
	    detail?: string;
	    extra?: string;
	    durMs?: number;
	
	    static createFrom(source: any = {}) {
	        return new ResultRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.seq = source["seq"];
	        this.target = source["target"];
	        this.port = source["port"];
	        this.state = source["state"];
	        this.detail = source["detail"];
	        this.extra = source["extra"];
	        this.durMs = source["durMs"];
	    }
	}
	export class Run {
	    id: string;
	    conversationId?: string;
	    projectId?: string;
	    trigger: string;
	    parentRunId?: string;
	    initiatingMessageId?: string;
	    playbookId?: string;
	    resumedTaskId?: string;
	    status: string;
	    pendingGateCount: number;
	    errorKind?: string;
	    outcomeJson?: string;
	    createdAt: number;
	    startedAt?: number;
	    finishedAt?: number;
	
	    static createFrom(source: any = {}) {
	        return new Run(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.conversationId = source["conversationId"];
	        this.projectId = source["projectId"];
	        this.trigger = source["trigger"];
	        this.parentRunId = source["parentRunId"];
	        this.initiatingMessageId = source["initiatingMessageId"];
	        this.playbookId = source["playbookId"];
	        this.resumedTaskId = source["resumedTaskId"];
	        this.status = source["status"];
	        this.pendingGateCount = source["pendingGateCount"];
	        this.errorKind = source["errorKind"];
	        this.outcomeJson = source["outcomeJson"];
	        this.createdAt = source["createdAt"];
	        this.startedAt = source["startedAt"];
	        this.finishedAt = source["finishedAt"];
	    }
	}
	export class RunEvent {
	    id: number;
	    runId: string;
	    kind: string;
	    label: string;
	    taskId?: string;
	    agentId?: string;
	    createdAt: number;
	    detailJson?: string;
	
	    static createFrom(source: any = {}) {
	        return new RunEvent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.runId = source["runId"];
	        this.kind = source["kind"];
	        this.label = source["label"];
	        this.taskId = source["taskId"];
	        this.agentId = source["agentId"];
	        this.createdAt = source["createdAt"];
	        this.detailJson = source["detailJson"];
	    }
	}
	
	
	export class TrafficFilter {
	    host?: string;
	    method?: string;
	    search?: string;
	    limit?: number;
	
	    static createFrom(source: any = {}) {
	        return new TrafficFilter(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.host = source["host"];
	        this.method = source["method"];
	        this.search = source["search"];
	        this.limit = source["limit"];
	    }
	}
	export class TrafficFlow {
	    id: string;
	    projectId: string;
	    conversationId?: string;
	    source: string;
	    method: string;
	    url: string;
	    host: string;
	    scheme?: string;
	    reqHeaders?: string;
	    reqBody?: string;
	    reqBodySha256?: string;
	    respStatus?: number;
	    respHeaders?: string;
	    respBody?: string;
	    respBodySha256?: string;
	    durationMs?: number;
	    startedAt: number;
	
	    static createFrom(source: any = {}) {
	        return new TrafficFlow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.projectId = source["projectId"];
	        this.conversationId = source["conversationId"];
	        this.source = source["source"];
	        this.method = source["method"];
	        this.url = source["url"];
	        this.host = source["host"];
	        this.scheme = source["scheme"];
	        this.reqHeaders = source["reqHeaders"];
	        this.reqBody = source["reqBody"];
	        this.reqBodySha256 = source["reqBodySha256"];
	        this.respStatus = source["respStatus"];
	        this.respHeaders = source["respHeaders"];
	        this.respBody = source["respBody"];
	        this.respBodySha256 = source["respBodySha256"];
	        this.durationMs = source["durationMs"];
	        this.startedAt = source["startedAt"];
	    }
	}

}

export namespace taskmgr {
	
	export class DTO {
	    id: string;
	    tool: string;
	    toolVersion: string;
	    status: string;
	    failReason?: string;
	    conversationId?: string;
	    runId?: string;
	    projectId?: string;
	    params: Record<string, any>;
	    workdir: string;
	    createdAt: number;
	    startedAt?: number;
	    finishedAt?: number;
	    counters: Record<string, number>;
	    done?: number;
	    total?: number;
	    detection?: string;
	    detectionNote?: string;
	    detectionRule?: string;
	    gateLevel?: string;
	    gateReason?: string;
	    gateSubject?: string;
	    gateDecision?: string;
	
	    static createFrom(source: any = {}) {
	        return new DTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.tool = source["tool"];
	        this.toolVersion = source["toolVersion"];
	        this.status = source["status"];
	        this.failReason = source["failReason"];
	        this.conversationId = source["conversationId"];
	        this.runId = source["runId"];
	        this.projectId = source["projectId"];
	        this.params = source["params"];
	        this.workdir = source["workdir"];
	        this.createdAt = source["createdAt"];
	        this.startedAt = source["startedAt"];
	        this.finishedAt = source["finishedAt"];
	        this.counters = source["counters"];
	        this.done = source["done"];
	        this.total = source["total"];
	        this.detection = source["detection"];
	        this.detectionNote = source["detectionNote"];
	        this.detectionRule = source["detectionRule"];
	        this.gateLevel = source["gateLevel"];
	        this.gateReason = source["gateReason"];
	        this.gateSubject = source["gateSubject"];
	        this.gateDecision = source["gateDecision"];
	    }
	}

}

