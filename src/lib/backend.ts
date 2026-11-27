import type * as api from "./api/desktopSchemas";

// OpenAPI enums describe wire strings; embedded callers need no generated enum runtime.
type Wire<T> = T extends string
  ? `${T}`
  : T extends readonly (infer V)[]
    ? Wire<V>[]
    : T extends object
      ? { [K in keyof T]: Wire<T[K]> }
      : T;
type Result<T> = T | Promise<T>;
export type PublishRequest = Wire<api.PublishInput>;
export type TaskDetail = Wire<api.TaskDetail>;
export type CreatorDataPlatform = Wire<api.CreatorDataPlatform>;
export type PlatformId = Wire<api.PlatformId>;
export type TargetAction = "retry" | "resume" | "verify";

/** Implemented by Desktop services or the existing generated HTTP client. */
export interface MediaxBackend {
  health(): Result<Wire<api.HealthResponse>>;
  listAccounts(): Result<Wire<api.Account>[]>;
  refreshAccount(id: string): Result<Wire<api.Account>>;
  creatorAudience(id: string, platform: CreatorDataPlatform): Result<Wire<api.CreatorAudience>>;
  creatorWorks(id: string, platform: CreatorDataPlatform, page?: number): Result<Wire<api.CreatorWorks>>;
  platformCapabilities(platform: PlatformId): Result<Wire<api.PlatformCapabilities>>;
  publishTargetStatus(id: string, platform: PlatformId): Result<Wire<api.PublishTargetStatus>>;
  listTasks(): Result<{ tasks: Wire<api.Task>[]; targets: Wire<api.TaskTarget>[] }>;
  getTask(id: string): Result<TaskDetail>;
  createTask(input: PublishRequest): Result<TaskDetail>;
  rescheduleTask(id: string, scheduledAt: string): Result<TaskDetail>;
  calendar(from: string, to: string): Result<(TaskDetail & { when: string })[]>;
  targetAction(id: string, action: TargetAction): Result<TaskDetail>;
}
