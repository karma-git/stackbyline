import { test, expect } from "@playwright/test";
import AxeBuilder from "@axe-core/playwright";

test("Git imports show successes and fixes per file and keep retry admin-only", async ({
  page,
}) => {
  let admin = false;
  await page.route("**/api/me", async (route) => {
    const response = await route.fetch();
    const me = await response.json();
    if (admin) me.user.role = "admin";
    await route.fulfill({
      response,
      json: {
        ...me,
        features: { ...me.features, git: true },
        git_imports: true,
      },
    });
  });
  const merge = {
    connection: "engineering",
    provider: "github",
    request_number: 42,
    sha: "a".repeat(40),
    updated_at: "2026-09-10T10:00:00Z",
  };
  const published = {
    ...merge,
    path: "articles/go/pools.md",
    status: "published",
    version: 2,
    slug: "pools",
  };
  let retried = false;
  const rejected = {
    ...merge,
    path: "articles/" + "данные".repeat(14) + ".md",
    status: "Access denied",
    hint: "Check the publishing role and retry.",
    retryable: true,
  };
  await page.route("**/api/git/imports", (route) =>
    route.fulfill({
      json: {
        items: [
          published,
          retried
            ? { ...published, path: rejected.path, slug: "fixed" }
            : rejected,
          {
            ...merge,
            path: "articles/diagram.md",
            status: "Upload an image.",
            code: "image.source",
            line: 7,
            column: 5,
            hint: "Correct the Markdown in Git.",
          },
          {
            ...published,
            sha: "b".repeat(40),
            status: "unchanged",
            slug: "older",
          },
        ],
        before: 3,
      },
    }),
  );
  await page.route("**/api/git/imports?before=3", (route) =>
    route.fulfill({
      json: {
        items: [
          {
            ...published,
            provider: "gitlab",
            request_number: 30,
            status: "unchanged",
          },
        ],
        before: 0,
      },
    }),
  );
  await page.route("**/api/admin/git/engineering/retry/42", (route) => {
    expect(route.request().method()).toBe("POST");
    expect(route.request().headers()["x-community"]).toBe("1");
    retried = true;
    return route.fulfill({ json: { files: [] } });
  });
  await page.goto("/");
  await page.getByRole("button", { name: /Maya Chen/ }).click();
  await page.getByRole("button", { name: "Account", exact: true }).click();
  await page.getByRole("menuitem", { name: "Git imports" }).click();
  await expect(
    page.getByRole("region", { name: "engineering · PR #42 · " + merge.sha }),
  ).toBeVisible();
  const { violations } = await new AxeBuilder({ page })
    .include("main")
    .analyze();
  expect(violations.map((v) => v.id)).toEqual([]);
  await expect(page.getByText("Published · Version 2")).toBeVisible();
  await expect(
    page.getByRole("link", { name: "/article/pools" }),
  ).toHaveAttribute("href", "/article/pools");
  await expect(page.getByText("articles/diagram.md · 7:5")).toBeVisible();
  await expect(page.getByText("image.source")).toBeVisible();
  await expect(page.getByText(rejected.hint)).toBeVisible();
  await expect(page.getByRole("button", { name: "Retry merge" })).toHaveCount(
    0,
  );
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  ).toBe(true);
  await page.getByRole("button", { name: "Older files" }).click();
  await expect(
    page.getByRole("heading", { name: "engineering · MR !30" }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Latest imports" }).click();
  await expect(page.getByText("Access denied")).toBeVisible();
  admin = true;
  // Demo deliberately does not serve the /git-imports deep link.
  await page.goto("/");
  await page.getByRole("button", { name: "Account", exact: true }).click();
  await page.getByRole("menuitem", { name: "Git imports" }).click();
  page.once("dialog", (dialog) => dialog.accept());
  await page.getByRole("button", { name: "Retry merge" }).click();
  await expect(
    page.getByRole("link", { name: "/article/fixed" }),
  ).toBeVisible();
  await expect(page.getByText("Access denied")).toHaveCount(0);
});

test("accounts without an assigned Git project never request import history", async ({
  page,
}) => {
  const requests: string[] = [];
  page.on("request", (req) => {
    if (req.url().includes("/api/git/imports")) requests.push(req.url());
  });
  await page.goto("/");
  await page.getByRole("button", { name: /Sam Taylor/ }).click();
  await page.getByRole("button", { name: "Account", exact: true }).click();
  await expect(page.getByRole("menuitem", { name: "Git imports" })).toHaveCount(
    0,
  );
  expect((await page.goto("/git-imports"))?.status()).toBe(404);
  expect(requests).toEqual([]);
});

test("Git originals support export and translation review without a local editor", async ({
  page,
}) => {
  await page.goto("/");
  await page.getByRole("button", { name: /Maya Chen/ }).click();
  await expect(page.locator(".feed-card").first()).toBeVisible();
  const link = page.getByRole("link", {
    name: "Running Karpenter in production",
    exact: true,
  });
  const slug = (await link.getAttribute("href"))!.split("/").at(-1)!;
  // The passwordless demo doesn't accept webhooks. Use its owner and layout
  // with the same response shape as a published Git article.
  await page.route("**/api/articles/" + slug, async (route) => {
    const response = await route.fetch();
    const article = await response.json();
    await route.fulfill({
      response,
      json: { ...article, git: true, body: "" },
    });
  });
  await link.click();
  await expect(page.getByText("Published from Git")).toBeVisible();
  await expect(
    page.getByRole("link", { name: "Edit", exact: true }),
  ).toHaveCount(0);
  await expect(page.getByRole("link", { name: "Markdown" })).toHaveAttribute(
    "href",
    "/api/articles/" + slug + "/export",
  );
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  ).toBe(true);
  if (process.env.RELAY_LOCAL_PILOT === "true") {
    await page.route("**/api/articles/" + slug + "/translation", (route) =>
      route.fulfill({
        json: {
          slug,
          version: 1,
          git: true,
          status: "published",
          state: "ready",
          language: "en",
          source_language: "ru",
          draft_id: 1,
          manual: false,
          source: { title: "Статья", html: "<p>Текст</p>" },
          translation: { title: "Article", html: "<p>Text</p>" },
          english: { title: "Article", html: "<p>Text</p>" },
        },
      }),
    );
    await page.getByRole("link", { name: "Translation", exact: true }).click();
    await expect(
      page.getByRole("link", { name: "View original" }),
    ).toHaveAttribute("href", "/article/" + slug);
    await expect(page.getByRole("link", { name: "Edit original" })).toHaveCount(
      0,
    );
    await expect(
      page.getByRole("button", { name: "Publish English" }),
    ).toBeVisible();
  }
});

test("authors select a verified Git address separately from their mirror history", async ({
  page,
}) => {
  let address = "";
  let profileReads = 0;
  let adminCalls = 0;
  await page.route("**/api/me", async (route) => {
    const response = await route.fetch();
    const me = await response.json();
    await route.fulfill({
      response,
      json: {
        ...me,
        features: { ...me.features, git_mirror: true },
        git_imports: false,
      },
    });
  });
  await page.route("**/api/admin/mirrors/**", (route) => {
    adminCalls++;
    return route.abort();
  });
  await page.route("**/api/git/profiles", async (route) => {
    if (route.request().method() === "PUT") {
      expect(route.request().postDataJSON()).toEqual({
        issuer: "https://login.example.org",
        login: "maya",
        email: "private-alias@example.org",
      });
      address = "private-alias@example.org";
      return route.fulfill({ json: { ok: true } });
    }
    profileReads++;
    return route.fulfill({
      json: [
        {
          issuer: "https://login.example.org",
          login: "",
          preferred_login: "maya",
          connect: "/auth/login?intent=git",
          verified_emails: ["private-alias@example.org"],
          email: address,
        },
      ],
    });
  });
  await page.route("**/api/git/mirrors", (route) =>
    route.fulfill({
      json: {
        connections: ["portal"],
        before: 0,
        items: [
          {
            id: 12,
            slug: "first-publication-a12bc34de567",
            connection: "portal",
            version: 2,
            operation: "Update",
            state: address ? "ready" : "needs_identity",
            attempts: address ? 1 : 0,
            path: address
              ? "portal/maya/first-publication-a12bc34de567.md"
              : null,
            queued_at: "2026-09-10T10:00:00Z",
            sha: address ? "a".repeat(40) : null,
          },
        ],
      },
    }),
  );
  await page.goto("/");
  await page.getByRole("button", { name: /Maya Chen/ }).click();
  await page.getByRole("button", { name: "Account", exact: true }).click();
  await page.getByRole("menuitem", { name: "Git mirrors" }).click();
  await expect(page.getByText("Git profile required")).toBeVisible();
  expect(profileReads).toBe(0);
  await expect(page.getByText("Sync existing articles")).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Retry mirror" })).toHaveCount(
    0,
  );
  await page.getByText("Your Git profile").click();
  await expect(page.getByLabel("Git login")).toHaveValue("maya");
  await expect(
    page.getByRole("link", { name: "Verify with SSO" }),
  ).toHaveAttribute("href", "/auth/login?intent=git");
  const save = page.getByRole("button", { name: "Use for Git commits" });
  await expect(save).toBeDisabled();
  await page
    .getByLabel("Verified commit email")
    .selectOption("private-alias@example.org");
  await save.click();
  await expect(page.getByText("Synced", { exact: true })).toBeVisible();
  await expect(
    page.getByRole("region", { name: "Mirror history" }),
  ).not.toContainText("@");
  expect(adminCalls).toBe(0);
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= window.innerWidth,
    ),
  ).toBe(true);
  expect(
    (await new AxeBuilder({ page }).include("main").analyze()).violations.map(
      (v) => v.id,
    ),
  ).toEqual([]);
});

test("admins switch from imports to mirrors, retry failed jobs and preview sync", async ({
  page,
}) => {
  let retried = false;
  let queued = false;
  await page.route("**/api/me", async (route) => {
    const response = await route.fetch();
    const me = await response.json();
    if (me.user.id) me.user.role = "admin";
    await route.fulfill({
      response,
      json: {
        ...me,
        features: { ...me.features, git: true, git_mirror: true },
        git_imports: true,
      },
    });
  });
  await page.route("**/api/git/imports", (route) =>
    route.fulfill({ json: { items: [], before: 0 } }),
  );
  await page.route("**/api/git/mirrors", (route) =>
    route.fulfill({
      json: {
        connections: ["portal"],
        before: 0,
        items: [
          {
            id: 7,
            connection: "portal",
            version: 2,
            operation: "Update",
            state: retried ? "ready" : "failed",
            attempts: 1,
            path: "portal/maya/" + "long-path-".repeat(10) + "a12bc34de567.md",
            queued_at: "2026-09-10T10:00:00Z",
            sha: retried ? "b".repeat(40) : null,
            error: retried
              ? ""
              : "GitLab denied access. Check the project token and branch permissions.",
          },
        ],
      },
    }),
  );
  await page.route("**/api/admin/mirrors/7/retry", (route) => {
    expect(route.request().method()).toBe("POST");
    expect(route.request().headers()["x-community"]).toBe("1");
    retried = true;
    return route.fulfill({ json: { ok: true } });
  });
  await page.route("**/api/admin/mirrors/portal/reconcile", (route) => {
    if (route.request().method() === "POST") {
      expect(route.request().postDataJSON()).toEqual({ preview: "reviewed" });
      queued = true;
    }
    return route.fulfill({
      json: {
        preview: "reviewed",
        after: 0,
        items: [
          {
            id: 1,
            version: 1,
            path: "portal/maya/ready.md",
            operation: "Publish",
          },
        ],
      },
    });
  });
  await page.goto("/");
  await page.getByRole("button", { name: /Maya Chen/ }).click();
  await page.getByRole("button", { name: "Account", exact: true }).click();
  await page.getByRole("menuitem", { name: "Git activity" }).click();
  await expect(
    page.getByRole("heading", { name: "Git imports" }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Mirrors", exact: true }).click();
  await expect(page.getByText(/GitLab denied access/)).toBeVisible();
  await page.getByRole("button", { name: "Retry mirror" }).click();
  await expect(page.getByText("bbbbbbbbbbbb", { exact: false })).toBeVisible();
  await page.getByText("Sync existing articles").click();
  await page.getByRole("button", { name: "Preview sync" }).click();
  await expect(page.getByText("portal/maya/ready.md")).toBeVisible();
  expect(queued).toBe(false);
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= window.innerWidth,
    ),
  ).toBe(true);
  expect(
    (await new AxeBuilder({ page }).include("main").analyze()).violations.map(
      (v) => v.id,
    ),
  ).toEqual([]);
  await page.getByRole("button", { name: "Queue 1 job" }).click();
  await expect.poll(() => queued).toBe(true);
});
