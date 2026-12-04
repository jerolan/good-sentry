import assert from "node:assert/strict";
import { readFile, writeFile } from "node:fs/promises";
import { createRequire } from "node:module";
import { join } from "node:path";

const require = createRequire(import.meta.url);
const { chromium } = require(process.env.PLAYWRIGHT_CORE_PATH || "playwright-core");
const [side, origin, work] = process.argv.slice(2);
assert.ok(["reference", "candidate", "return"].includes(side));
const state = JSON.parse(await readFile(join(work, "sdk.json"), "utf8"));
const proofPath = join(work, "comments-proof.json");
const proof = JSON.parse(await readFile(proofPath, "utf8"));
const dsn = new URL(state.dsn);
assert.equal(origin, `http://127.0.0.1:${dsn.port}`);
assert.equal(dsn.hostname, "127.0.0.1");

const candidate = side === "candidate";
const detail = candidate
  ? `/projects${dsn.pathname}/issues/${proof.issue}`
  : `/${state.org}/issues/${proof.issue}`;
const commentAPI = `/api/0/organizations/${state.org}/issues/${proof.issue}/comments/`;
const browser = await chromium.launch({
  executablePath: process.env.GOODSENTRY_TEST_CHROMIUM,
  args: ["--no-sandbox", "--disable-background-networking"],
});
try {
  const page = await browser.newPage({ viewport: { width: 1320, height: 880 } });
  page.setDefaultTimeout(9000);
  await page.goto(origin + "/login");
  await page.locator(candidate ? "input[name=identity]" : "input[type=email]").fill(state.login.email);
  await page.locator("input[type=password]").fill(state.login.password);
  await page.getByRole("button", { name: /^(log in|login|sign in)$/i }).click();
  await page.waitForURL(url => url.pathname !== "/login");
  await page.goto(origin + detail);
  await page.locator(candidate ? 'a[href="#issue-comments"]' : 'a[href$="/comments"]').click();

  const section = candidate ? page.locator("#issue-comments") : page;
  const text = value => candidate
    ? section.locator("p.message").and(section.getByText(value, { exact: true }))
    : section.getByText(value, { exact: true });
  const row = value => section.locator(candidate ? "[data-issue-comment-id]" : ".comment").filter({ hasText: value });
  const confirmDelete = comment => comment.getByRole("button", { name: "Delete comment", exact: true });
  const readComments = async () => {
    const response = await page.request.get(origin + commentAPI);
    assert.equal(response.status(), 200);
    return response.json();
  };
  async function updateReferenceComment(value, method, data) {
    const comment = (await readComments()).find(item => item.data.text === value);
    assert.equal(comment?.user?.email, state.login.email);
    const csrf = (await page.context().cookies(origin)).find(cookie => cookie.name === "csrftoken");
    assert.ok(csrf);
    const response = await page.request.fetch(origin + commentAPI + comment.id + "/", {
      method, data, headers: { "X-CSRFToken": csrf.value, Referer: page.url() },
    });
    assert.equal(response.status(), method === "PUT" ? 200 : 204);
    if (method === "PUT") {
      const edited = await response.json();
      assert.equal(edited.id, comment.id);
      assert.equal(edited.dateCreated, comment.dateCreated);
      assert.deepEqual(edited.user, comment.user);
    }
    return comment.id;
  }
  const showComment = async value => {
    await text(value).waitFor();
    assert.equal(await row(value).getByText(state.login.email, { exact: true }).count(), 1);
  };
  const created = `Synthetic ${side} triage note for browser parity`;
  const updated = `${created}, edited`;
  const deleted = `Synthetic ${side} temporary handoff note`;

  async function submit(value) {
    await section.getByRole("textbox", { name: "Comment", exact: true }).fill(value);
    await section.getByRole("button", { name: candidate ? "Add comment" : "Submit Comment", exact: true }).click();
    await showComment(value);
  }

  if (side !== "reference") {
    await showComment(proof.referenceComment);
    await text(proof.referenceDeleted).waitFor({ state: "hidden" });
  }
  if (side === "return") {
    await showComment(proof.candidateComment);
    await text(proof.candidateDeleted).waitFor({ state: "hidden" });
  } else {
    await section.getByRole("textbox", { name: "Comment", exact: true }).waitFor();
    if (await text(created).count() === 0) await submit(created);
    await showComment(created);
    const original = row(created);
    let identity;
    if (candidate) {
      identity = {
        id: await original.getAttribute("data-issue-comment-id"),
        created: await original.locator("time").getAttribute("datetime"),
      };
      await original.getByText("Edit comment", { exact: true }).click();
      await original.getByRole("textbox", { name: "Comment" }).fill(updated);
      await original.getByRole("button", { name: "Save comment", exact: true }).click();
    } else {
      assert.equal(await original.getByRole("button", { name: "Edit comment", exact: true }).count(), 0);
      assert.equal(await confirmDelete(original).count(), 0);
      const stored = (await readComments()).find(item => item.data.text === created);
      proof.referenceCommentAuthorIDType = typeof stored.user.id;
      await updateReferenceComment(created, "PUT", { data: { text: updated } });
      await page.reload();
    }
    await showComment(updated);
    if (identity) {
      assert.equal(await row(updated).getAttribute("data-issue-comment-id"), identity.id);
      assert.equal(await row(updated).locator("time").getAttribute("datetime"), identity.created);
      proof.candidateIdentity = identity;
    }
    await text(created).waitFor({ state: "hidden" });
    await submit(deleted);
    if (candidate) {
      proof.candidateDeletedID = Number(await row(deleted).getAttribute("data-issue-comment-id"));
      await row(deleted).locator("summary").filter({ hasText: /^Delete comment$/ }).click();
      await confirmDelete(row(deleted)).click();
    } else {
      proof.referenceDeletedID = await updateReferenceComment(deleted, "DELETE");
      await page.reload();
      await showComment(updated);
    }
    await text(deleted).waitFor({ state: "hidden" });
    proof[`${side}Comment`] = updated;
    proof[`${side}Deleted`] = deleted;
    await writeFile(proofPath, JSON.stringify(proof));
  }

  if (!candidate) {
    const comments = await readComments();
    const retained = [proof.referenceComment, proof.candidateComment].filter(Boolean);
    const observed = retained.map(value => {
      const comment = comments.find(item => item.data.text === value);
      assert.equal(comment?.user?.email, state.login.email);
      return { id: comment.id, dateCreated: comment.dateCreated };
    });
    if (side === "reference") {
      proof.referenceIdentity = observed[0];
      await writeFile(proofPath, JSON.stringify(proof));
    } else {
      assert.deepEqual(observed[0], proof.referenceIdentity);
      assert.equal(String(observed[1].id), proof.candidateIdentity.id);
      assert.equal(Date.parse(observed[1].dateCreated), Date.parse(proof.candidateIdentity.created));
      assert.ok(comments.every(item => ![proof.referenceDeletedID, proof.candidateDeletedID].includes(item.id)));
      assert.ok(comments.every(item => ![proof.referenceDeleted, proof.candidateDeleted].includes(item.data.text)));
    }
    console.log(JSON.stringify({ side, issue: proof.issue, observed, referenceCommentAuthorIDType: proof.referenceCommentAuthorIDType }));
  } else {
    await page.reload();
    await showComment(updated);
    assert.equal(await text(deleted).count(), 0);
    console.log(JSON.stringify({ side, issue: proof.issue, retained: await row(updated).getAttribute("data-issue-comment-id") }));
  }
} finally {
  await browser.close();
}
