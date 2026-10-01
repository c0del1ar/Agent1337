export namespace main {
	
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

