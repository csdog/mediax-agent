import { expect, mock, test } from "bun:test";
import {
  Client,
  InMemoryTransport,
  StreamableHTTPClientTransport,
} from "@modelcontextprotocol/client";
import type { CreatorDataPlatform } from "../lib/backend";
import { createMediaxMcp, handleMediaxMcpRequest, type MediaxBackend } from "./index";

function fixture() {
  const getTask = mock((id: string) => ({
    task: {
      id,
      contentKind: "image" as const,
      title: null,
      body: "正文",
      images: [],
      createdAt: "2099-01-01T00:00:00Z",
    },
    targets: [],
  }));
  const createTask = mock(() => getTask("new-task"));
  const fetchedAt = "2099-01-01T00:00:00Z";
  const creatorAudience = mock((id: string, platform: CreatorDataPlatform) => ({
    accountId: id, platform, fetchedAt, graphs: [],
  }));
  const creatorWorks = mock((id: string, platform: CreatorDataPlatform, page = 1) => ({
    accountId: id, platform, fetchedAt, graphs: [],
    pagination: { page, pageSize: 20, total: 0, hasMore: false },
  }));
  const backend: MediaxBackend = {
    platformCapabilities: (platform) => ({
      platform, login: { refresh: true }, publish: [], publishStatus: [], creatorData: [],
    }),
    publishTargetStatus: (targetId, platform) => ({
      targetId, platform, localStatus: "submitted",
      platformVerification: { state: "unconfirmed" }, managementUrl: null,
    }),
    creatorAudience,
    creatorWorks,
    health: () => ({ ok: true, version: "test" }),
    listAccounts: () => [],
    refreshAccount: () => {
      throw new Error("private exception /Users/person/token");
    },
    listTasks: () => ({ tasks: [], targets: [] }),
    getTask,
    createTask,
    rescheduleTask: (id) => getTask(id),
    calendar: () => [],
    targetAction: (id) => getTask(id),
  };
  return { backend, createTask, getTask, creatorAudience, creatorWorks };
}

test("embedded tools call only the injected backend and reject invalid input before side effects", async () => {
  const { backend, createTask, creatorAudience, creatorWorks } = fixture();
  const server = createMediaxMcp({ backend, version: "test" });
  const client = new Client({ name: "test", version: "1" });
  const [clientTransport, serverTransport] = InMemoryTransport.createLinkedPair();
  await server.connect(serverTransport);
  await client.connect(clientTransport);
  try {
    const { tools } = await client.listTools();
    expect(tools).toHaveLength(15);
    const capabilities = await client.callTool({
      name: "platform_capabilities",
      arguments: { platform: "bilibili" },
    });
    expect(capabilities.structuredContent).toMatchObject({ data: { platform: "bilibili" } });
    const status = await client.callTool({
      name: "publish_target_status",
      arguments: { targetId: "target", platform: "bilibili" },
    });
    expect(status.structuredContent).toMatchObject({ data: {
      targetId: "target", localStatus: "submitted", platformVerification: { state: "unconfirmed" },
    } });
    for (const name of ["creator_audience", "creator_works"])
      expect(tools.find((t) => t.name === name)?.annotations?.readOnlyHint).toBe(true);
    expect((await client.callTool({
      name: "creator_works",
      arguments: { accountId: "b", platform: "bilibili", page: 0 },
    })).isError).toBe(true);
    for (const args of [{ accountId: "b" }, { accountId: "b", platform: "facebook" }])
      expect((await client.callTool({ name: "creator_works", arguments: args })).isError).toBe(true);
    expect(creatorWorks).not.toHaveBeenCalled();
    const audience = await client.callTool({
      name: "creator_audience",
      arguments: { accountId: "b", platform: "bilibili" },
    });
    expect(audience.structuredContent).toMatchObject({ data: { accountId: "b", platform: "bilibili", graphs: [] } });
    expect(creatorAudience).toHaveBeenCalledWith("b", "bilibili");
    const works = await client.callTool({
      name: "creator_works",
      arguments: { accountId: "b", platform: "bilibili", page: 2 },
    });
    expect(works.structuredContent).toMatchObject({ data: { pagination: { page: 2, hasMore: false } } });
    expect(creatorWorks).toHaveBeenCalledWith("b", "bilibili", 2);
    for (const platform of ["zhihu", "kuaishou", "douyin"] as const) {
      const result = await client.callTool({
        name: "creator_works",
        arguments: { accountId: "selected", platform, page: 1 },
      });
      expect(result.structuredContent).toMatchObject({ data: { platform, accountId: "selected" } });
      expect(creatorWorks).toHaveBeenCalledWith("selected", platform, 1);
    }
    expect(tools.find((t) => t.name === "accounts_list")?.annotations?.readOnlyHint).toBe(true);
    expect(tools.find((t) => t.name === "task_create")?.annotations?.readOnlyHint).toBe(false);
    for (const args of [
      { kind: "image", targets: [] },
      { kind: "image", targets: [{ accountId: "a", identityId: "abc", kind: "profile" }] },
      {
        kind: "image",
        targets: [{ accountId: "a", identityId: "1", kind: "profile" }],
        scheduledAt: "tomorrow",
      },
    ])
      expect((await client.callTool({ name: "task_create", arguments: args })).isError).toBe(true);
    expect(createTask).not.toHaveBeenCalled();
    const payload = {
      kind: "image",
      body: "换行\n$()",
      targets: [{ accountId: "a", identityId: "1", kind: "profile" }],
      scheduledAt: "2099-01-01T08:00:00+08:00",
    };
    const result = await client.callTool({ name: "task_create", arguments: payload });
    expect(result.isError).not.toBe(true);
    expect(createTask).toHaveBeenCalledTimes(1);
    expect(createTask).toHaveBeenCalledWith(payload);
    expect(result.structuredContent).toMatchObject({ data: { task: { id: "new-task" } } });
    const failure = await client.callTool({
      name: "account_refresh",
      arguments: { accountId: "a" },
    });
    expect(failure.isError).toBe(true);
    expect(JSON.stringify(failure)).not.toContain("/Users");
    expect(JSON.stringify(failure)).not.toContain("private exception");
  } finally {
    await client.close();
    await server.close();
  }
});

test("stateless HTTP serves concurrent clients without sharing response transports", async () => {
  const { backend, getTask } = fixture();
  const server = Bun.serve({
    hostname: "127.0.0.1",
    port: 0,
    fetch: (req) => handleMediaxMcpRequest(req, { backend, version: "test" }),
  });
  const clients = [
    new Client({ name: "one", version: "1" }),
    new Client({ name: "two", version: "1" }),
  ];
  try {
    await Promise.all(
      clients.map((client) =>
        client.connect(
          new StreamableHTTPClientTransport(new URL(`http://127.0.0.1:${server.port}/mcp`)),
        ),
      ),
    );
    const results = await Promise.all(
      clients.map((client, i) =>
        client.callTool({ name: "task_get", arguments: { taskId: `task-${i}` } }),
      ),
    );
    expect(results[0]?.structuredContent).toMatchObject({ data: { task: { id: "task-0" } } });
    expect(results[1]?.structuredContent).toMatchObject({ data: { task: { id: "task-1" } } });
    expect(getTask).toHaveBeenCalledTimes(2);
  } finally {
    await Promise.all(clients.map((client) => client.close()));
    server.stop(true);
  }
});
