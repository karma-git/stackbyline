import { test, expect } from "@playwright/test";

test("the author can open an MCP draft in the Stackbyline editor", async ({
  page,
}) => {
  test.skip(process.env.ENABLE_MCP !== "true", "requires the local MCP pilot");
  await page.goto("/");
  await page.getByRole("button", { name: /Maya Chen/ }).click();
  await expect(
    page.getByRole("heading", { name: "Community feed" }),
  ).toBeVisible();
  const result = await page.request.post("/api/tokens", {
    headers: { "X-Community": "1" },
    data: { scope: "draft" },
  });
  const { id, token } = await result.json();
  try {
    const response = await page.request.post("/mcp", {
      headers: {
        Authorization: "Bearer " + token,
        Accept: "application/json, text/event-stream",
      },
      data: {
        jsonrpc: "2.0",
        id: 1,
        method: "tools/call",
        params: {
          name: "create_draft",
          arguments: {
            title: "Test from MCP",
            body: "Synthetic text",
            related: [
              {
                repository: "team/project",
                path: "config/nodes.yaml",
                symbol: "workers",
              },
            ],
            idempotency_key: "e2e-" + Date.now(),
          },
        },
      },
    });
    const data = await response.json();
    await page.context().clearCookies();
    await page.goto(data.result.structuredContent.editor_url);
    await page.getByRole("button", { name: /Maya Chen/ }).click();
    await expect(page.getByLabel("Title")).toHaveValue("Test from MCP");
    await expect(page.locator(".cm-content")).toContainText("Synthetic text");
    const refs = page.getByLabel("Related code");
    await expect(refs).toContainText(
      "team/project / config/nodes.yaml · workers",
    );
    await page.getByLabel("Title").fill("Updated from the web editor");
    await expect(page.getByText("Saved", { exact: true })).toBeVisible();
    await page.reload();
    await expect(page.getByLabel("Title")).toHaveValue(
      "Updated from the web editor",
    );
    await expect(refs).toContainText("workers");
    await refs.getByRole("button", { name: /Remove reference/ }).click();
    await expect(page.getByText("Saved", { exact: true })).toBeVisible();
    await page.reload();
    await expect(page.getByLabel("Title")).toHaveValue(
      "Updated from the web editor",
    );
    await expect(refs).toHaveCount(0);
  } finally {
    await page.request.delete("/api/tokens/" + id, {
      headers: { "X-Community": "1" },
    });
  }
});
