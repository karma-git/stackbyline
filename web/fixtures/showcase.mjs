import { chromium } from "@playwright/test";
import { preview } from "vite";
import assert from "node:assert/strict";
import { fileURLToPath } from "node:url";

const site = await preview({build:{outDir:"showcase-dist"}, preview:{host:"127.0.0.1",port:4188}});
const browser = await chromium.launch({executablePath:process.env.CHROMIUM});
try {
  for (const width of [1440,390]) {
    const page = await browser.newPage({viewport:{width,height:930}});
    const errors = [];
    page.setDefaultTimeout(4500);
    page.on("pageerror", e=>{console.error(e.message);errors.push(e.message)});
    page.on("request", r=>{if(r.method()!=="GET"||r.url().includes("/api/"))errors.push(r.url())});
    await page.goto(site.resolvedUrls.local[0]);
    await page.locator(".feed-card").first().waitFor();
    assert.equal(await page.locator(".feed-card").count(),6);
    assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
    await page.evaluate(()=>document.fonts.ready);
    if(process.env.CAPTURE && width===1440)await page.screenshot({path:fileURLToPath(new URL("../../docs/feed.png",import.meta.url))});
    await page.getByRole("link",{name:"Running Karpenter in production"}).click();
    await page.locator(".reader").waitFor();
    assert.match(await page.getByLabel("Related code").innerText(),/consolidateAfter/);
    await page.getByRole("link",{name:"Edit",exact:true}).click();
    await page.locator(".cm-editor").waitFor();
    if(width===1440){
      await page.locator(".preview h2").first().waitFor();
      if(process.env.CAPTURE)await page.screenshot({path:fileURLToPath(new URL("../../docs/editor.png",import.meta.url))});
    }
    await page.getByLabel("Title",{exact:true}).fill("My demo update");
    await page.getByRole("button",{name:"Update",exact:true}).click();
    await page.getByRole("heading",{name:"My demo update"}).waitFor();
    const markdown = await page.getByRole("link",{name:"Markdown",exact:true}).getAttribute("href");
    assert.match(decodeURIComponent(markdown),/consolidateAfter/);
    await page.getByRole("button",{name:"Account"}).click();
    await page.getByRole("menuitem",{name:"Sam Taylor"}).click();
    await page.getByRole("link",{name:"My demo update"}).click();
    await page.getByRole("textbox",{name:"Comment"}).fill("Helpful!");
    await page.getByRole("button",{name:"Comment",exact:true}).click();
    await page.getByText("Helpful!",{exact:true}).waitFor();
    await page.getByRole("button",{name:"Account"}).click();
    await page.getByRole("menuitem",{name:"Reset demo"}).click();
    await page.getByRole("link",{name:"Running Karpenter in production"}).waitFor();
    assert.deepEqual(errors,[]);
    console.log("Demo passed",width);
    await page.close();
  }
} finally {
  await browser.close();
  await site.close();
}
