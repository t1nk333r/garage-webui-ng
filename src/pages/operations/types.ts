//
// Garage Admin API v2 shapes for the node-level operations. Every one of them
// takes a `node` parameter ("*" for all nodes, or a node ID) and answers per
// node: `success` maps node IDs to results, `error` maps node IDs to messages.

export type MultiNode<T> = {
  success: Record<string, T>;
  error: Record<string, string>;
};

/** "*" for every node, or one node's ID. */
export type NodeScope = string;

export type WorkerState =
  | "busy"
  | "idle"
  | "done"
  | { throttled: { durationSecs: number } };

export type Worker = {
  id: number;
  name: string;
  state: WorkerState;
  errors: number;
  consecutiveErrors: number;
  lastError?: { message: string; secsAgo: number } | null;
  tranquility?: number | null;
  progress?: string | null;
  queueLength?: number | null;
  persistentErrors?: number | null;
  freeform: string[];
};

export type BlockError = {
  blockHash: string;
  refcount: number;
  errorCount: number;
  lastTrySecsAgo: number;
  nextTryInSecs: number;
};

export type BlockVersion = {
  versionId: string;
  refDeleted: boolean;
  versionDeleted: boolean;
  garbageCollected: boolean;
  backlink?:
    | { object: { bucketId: string; key: string } }
    | {
        upload: {
          uploadId: string;
          bucketId?: string | null;
          key?: string | null;
          uploadDeleted: boolean;
          uploadGarbageCollected: boolean;
        };
      }
    | null;
};

export type BlockInfo = {
  blockHash: string;
  refcount: number;
  versions: BlockVersion[];
};

export type PurgeResult = {
  blocksPurged: number;
  objectsDeleted: number;
  uploadsDeleted: number;
  versionsDeleted: number;
  blockRefsPurged: number;
};

export type ScrubCommand = "start" | "pause" | "resume" | "cancel";

export type RepairType =
  | "tables"
  | "blocks"
  | "versions"
  | "multipartUploads"
  | "blockRefs"
  | "blockRc"
  | "rebalance"
  | "aliases"
  | "clearResyncQueue"
  | { scrub: ScrubCommand };
