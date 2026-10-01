export namespace gateway {
	
	export class Result {
	    taskId?: string;
	    status: string;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new Result(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.taskId = source["taskId"];
	        this.status = source["status"];
	        this.error = source["error"];
	    }
	}

}

export namespace main {
	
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
	export class ToolInfo {
	    name: string;
	    version: string;
	    category: string;
	    kind: string;
	    description: string;
	    params: registry.Param[];
	    maxTargets: number;
	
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

export namespace registry {
	
	export class Param {
	    name: string;
	    type: string;
	    required: boolean;
	    default?: any;
	    description: string;
	    enum?: string[];
	    min?: number;
	    max?: number;
	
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
	    }
	}

}

export namespace store {
	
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

}

export namespace taskmgr {
	
	export class DTO {
	    id: string;
	    tool: string;
	    toolVersion: string;
	    status: string;
	    failReason?: string;
	    conversationId?: string;
	    params: Record<string, any>;
	    workdir: string;
	    createdAt: number;
	    startedAt?: number;
	    finishedAt?: number;
	    counters: Record<string, number>;
	    done?: number;
	    total?: number;
	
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
	        this.params = source["params"];
	        this.workdir = source["workdir"];
	        this.createdAt = source["createdAt"];
	        this.startedAt = source["startedAt"];
	        this.finishedAt = source["finishedAt"];
	        this.counters = source["counters"];
	        this.done = source["done"];
	        this.total = source["total"];
	    }
	}

}

