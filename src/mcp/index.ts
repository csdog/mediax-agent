import { McpServer, WebStandardStreamableHTTPServerTransport } from "@modelcontextprotocol/server";
import { z } from "zod";
import { CreatorDataPlatform, PlatformId } from "../lib/api/desktopSchemas";
import type { MediaxBackend, PublishRequest } from "../lib/backend";
export type { MediaxBackend, PublishRequest, TaskDetail, TargetAction } from "../lib/backend";

const id = z.string().min(1).max(200);
const date = z.iso.datetime({ offset: true });
const bilibiliOptions = z.strictObject({
  creativeDeclaration: z.string().nullable().optional(),
  reprintSource: z.string().max(200).nullable().optional(),
});
const publish = z.strictObject({
  kind: z.enum(["article", "image", "video", "audio"]),
  title: z.string().nullable().optional(),
  body: z.string().max(500_000).optional(),
  paths: z.array(z.string()).max(30).optional(),
  targets: z
    .array(
      z.strictObject({
        accountId: z.string().min(1),
        identityId: z.string().regex(/^\d+$/),
        kind: z.enum(["profile", "page"]),
      }),
    )
    .min(1)
    .max(100),
  scheduledAt: date.nullable().optional(),
  fields: bilibiliOptions
    .extend({
      platformOptions: z.strictObject({ bilibili: bilibiliOptions.optional() }).optional(),
    })
    .nullable()
    .optional(),
}) satisfies z.ZodType<PublishRequest>;

export type MediaxMcpOptions = {
  backend: MediaxBackend;
  version: string;
  platformSchemas?: {
    capabilities: z.ZodType<Awaited<ReturnType<MediaxBackend["platformCapabilities"]>>>;
    targetStatus: z.ZodType<Awaited<ReturnType<MediaxBackend["publishTargetStatus"]>>>;
  };
  creatorDataSchemas?: {
    audience: z.ZodType<Awaited<ReturnType<MediaxBackend["creatorAudience"]>>>;
    works: z.ZodType<Awaited<ReturnType<MediaxBackend["creatorWorks"]>>>;
  };
  /** Desktop sanitizes errors here; exception details never become tool output. */
  formatError?: (error: unknown) => string | { code: string; message: string };
};

/** No Electron, filesystem discovery, HTTP listener, or CLI side effects. */
export function createMediaxMcp(options: MediaxMcpOptions) {
  const { backend } = options;
  const server = new McpServer({ name: "mediax", version: options.version });
  function tool<S extends z.ZodRawShape>(
    name: string,
    description: string,
    schema: z.ZodObject<S>,
    work: (args: z.output<z.ZodObject<S>>) => unknown | Promise<unknown>,
    readOnly = false,
    output: z.ZodType = z.unknown(),
  ) {
    server.registerTool(
      name,
      {
        description,
        inputSchema: schema,
        outputSchema: z.object({ data: output }),
        annotations: { readOnlyHint: readOnly, destructiveHint: !readOnly, openWorldHint: true },
      },
      async (args) => {
        try {
          const result = { data: await work(args) };
          return {
            structuredContent: result,
            content: [{ type: "text", text: JSON.stringify(result) }],
          };
        } catch (error) {
          const failure =
            options.formatError?.(error) ??
            "操作未完成，请检查桌面状态和任务记录后再决定是否重试。";
          return {
            isError: true,
            content: [{ type: "text", text: typeof failure === "string" ? failure : failure.message }],
            ...(typeof failure === "string" ? {} : { structuredContent: { error: failure } }),
          };
        }
      },
    );
  }
  const empty = z.strictObject({});
  tool("health", "Check whether MediaX Desktop is ready.", empty, () => backend.health(), true);
  tool(
    "accounts_list",
    "List accounts, supported content kinds and verified identities. Use these IDs when publishing.",
    empty,
    () => backend.listAccounts(),
    true,
  );
  tool(
    "account_refresh",
    "Refresh an account after the user completes login in Desktop; may open its page.",
    z.strictObject({ accountId: id }),
    ({ accountId }) => backend.refreshAccount(accountId),
  );
  const platformId = z.enum(PlatformId);
  tool(
    "platform_capabilities",
    "List a platform’s account, publishing, status and creator-data capabilities. Includes platform-specific publish option definitions.",
    z.strictObject({ platform: platformId }),
    ({ platform }) => backend.platformCapabilities(platform),
    true,
    options.platformSchemas?.capabilities,
  );
  tool(
    "publish_target_status",
    "Read the task target’s local status and platform publication evidence without changing either. Obtain targetId from task_get.",
    z.strictObject({ targetId: id, platform: platformId }),
    ({ targetId, platform }) => backend.publishTargetStatus(targetId, platform),
    true,
    options.platformSchemas?.targetStatus,
  );
  const creatorAccount = z.strictObject({ accountId: id, platform: z.enum(CreatorDataPlatform) });
  tool(
    "creator_audience",
    "Read aggregate audience data for the selected platform and signed-in creator account. Use accountId and platform from accounts_list.",
    creatorAccount,
    ({ accountId, platform }) => backend.creatorAudience(accountId, platform),
    true,
    options.creatorDataSchemas?.audience,
  );
  tool(
    "creator_works",
    "List works and metrics for the selected platform and signed-in creator account. Use accountId and platform from accounts_list and pagination.hasMore to paginate.",
    creatorAccount.extend({ page: z.number().int().positive().optional() }),
    ({ accountId, platform, page }) => backend.creatorWorks(accountId, platform, page),
    true,
    options.creatorDataSchemas?.works,
  );
  tool(
    "tasks_list",
    "List tasks and target states. After a creation timeout, inspect existing tasks before submitting again.",
    empty,
    () => backend.listTasks(),
    true,
  );
  tool(
    "task_get",
    "Read a task and its targets. Only verified targets are confirmed successful.",
    z.strictObject({ taskId: id }),
    ({ taskId }) => backend.getTask(taskId),
    true,
  );
  tool(
    "task_create",
    "Create and execute a publish task. Requires user authorization. Omit scheduledAt for immediate publishing; scheduling requires a future timestamp with timezone. Local assets use absolute paths. Success means task created, not published. Never automatically repeat after timeout.",
    publish,
    (input) => backend.createTask(input),
  );
  tool(
    "task_reschedule",
    "Reschedule a task whose targets are all still scheduled. Desktop must remain running.",
    z.strictObject({ taskId: id, scheduledAt: date }),
    ({ taskId, scheduledAt }) => backend.rescheduleTask(taskId, scheduledAt),
  );
  tool(
    "calendar_list",
    "List calendar entries in [from, to). Both timestamps require a timezone.",
    z
      .strictObject({ from: date, to: date })
      .refine((q) => Date.parse(q.from) < Date.parse(q.to), "结束时间必须晚于开始时间"),
    ({ from, to }) => backend.calendar(from, to),
    true,
  );
  for (const action of ["retry", "resume", "verify"] as const) {
    const descriptions = {
      retry:
        "Retry a clearly failed target after fixing its cause. Never retry submitted, unknown or verified targets.",
      resume:
        "Resume an awaiting_user target after the user completes login, captcha or identity selection in Desktop.",
      verify: "Check a submitted or unknown target without submitting it again.",
    };
    tool(
      `target_${action}`,
      descriptions[action],
      z.strictObject({ targetId: id }),
      ({ targetId }) => backend.targetAction(targetId, action),
    );
  }
  return server;
}

/** Embed in a host-owned authenticated HTTP route. JSON responses permit deterministic cleanup. */
export async function handleMediaxMcpRequest(
  request: Request,
  options: MediaxMcpOptions,
  parsedBody?: unknown,
): Promise<Response> {
  const server = createMediaxMcp(options);
  const transport = new WebStandardStreamableHTTPServerTransport({
    sessionIdGenerator: undefined,
    enableJsonResponse: true,
  });
  try {
    await server.connect(transport);
    const response = await transport.handleRequest(request, { parsedBody });
    // Consume before closing: the transport still owns its response stream.
    return new Response(await response.arrayBuffer(), {
      status: response.status,
      statusText: response.statusText,
      headers: response.headers,
    });
  } finally {
    await server.close();
  }
}
