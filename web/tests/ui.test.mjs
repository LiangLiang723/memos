import { strict as assert } from "node:assert";
import { readdirSync, readFileSync } from "node:fs";
import { join, sep } from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";
import ts from "typescript";
import { visibleToolbarCount } from "../src/components/ui/toolbar-layout.ts";
import { changeScope, dataViews, scopeFor } from "../src/lib/view-scope.ts";
import { getAttachmentType } from "../src/utils/attachment.ts";

test("playable sound files are inline media while MIDI and documents stay in the attachment list", () => {
  for (const type of ["audio/flac", "audio/mp4", "audio/webm;codecs=opus", "audio/mpeg", "audio/ogg"]) {
    assert.equal(getAttachmentType({ type }), "audio/*");
  }
  for (const type of ["audio/midi", "audio/x-midi", "application/x-midi", "application/pdf", "text/plain"]) {
    assert.notEqual(getAttachmentType({ type }), "audio/*");
  }
  assert.equal(getAttachmentType({ type: "video/mp4" }), "video/*");
});

test("the editor uses all available slots before putting the remaining actions under More", () => {
  // With 14px root text, icon-sm is 28px and gap-2 is 7px.
  const mobile = (width) => visibleToolbarCount(6, width, 28, 7);
  assert.equal(mobile(0), 0);
  assert.equal(mobile(28), 0);
  assert.equal(mobile(63), 1);
  assert.equal(mobile(133), 3);
  assert.equal(mobile(185), 4);
  assert.equal(mobile(202.75), 4);
  assert.equal(mobile(203), 6);
  assert.equal(mobile(1000), 6);
  assert.equal(visibleToolbarCount(5, 180, 30, 7.5), 5);
  assert.equal(visibleToolbarCount(5, 179.5, 30, 7.5), 3);
});

test("all five views, including birthdays, default to the workspace for a new or upgraded account", () => {
  assert.deepEqual(dataViews, ["attachments", "map", "calendar", "memories", "birthday"]);
  for (const view of dataViews) {
    assert.equal(scopeFor(undefined, view), "workspace");
    assert.equal(scopeFor([], view), "workspace");
  }
});

test("individual scope overrides are independent and a global change clears them", () => {
  const mine = changeScope([], "all", "mine");
  assert.deepEqual(mine, dataViews);
  const mixed = changeScope(mine, "birthday", "workspace");
  assert.equal(scopeFor(mine, "birthday"), "mine");
  assert.equal(scopeFor(mixed, "birthday"), "workspace");
  assert.equal(scopeFor(mixed, "memories"), "mine");
  const changed = changeScope(mixed, "map", "workspace");
  assert.equal(scopeFor(changed, "attachments"), "mine");
  assert.equal(scopeFor(changed, "map"), "workspace");
  assert.deepEqual(changeScope(changed, "all", "workspace"), []);
});

test("controls and date pickers are implemented in components/ui", () => {
  const root = fileURLToPath(new URL("../src/", import.meta.url));
  const violations = [];
  const nativeControls = new Set(["button", "input", "select", "option", "textarea", "label", "dialog", "progress", "audio"]);
  for (const path of readdirSync(root, { recursive: true })) {
    const file = path.split(sep).join("/");
    if (!/\.tsx?$/.test(file) || file.startsWith("components/ui/") || file.startsWith("types/proto/")) continue;
    const source = ts.createSourceFile(file, readFileSync(join(root, path), "utf8"), ts.ScriptTarget.Latest, true);
    const report = (node, message) => {
      const { line } = source.getLineAndCharacterOfPosition(node.getStart());
      violations.push(`${file}:${line + 1} ${message}`);
    };
    function visit(node) {
      if (ts.isImportDeclaration(node) && node.moduleSpecifier.text.startsWith("@radix-ui/"))
        report(node, "Wrap the primitive in components/ui");
      if (ts.isPropertyAccessExpression(node) && node.name.text === "showPicker") report(node, "Use DatePicker");
      if (ts.isPropertyAccessExpression(node) && file.endsWith(".tsx") && node.getText() === "window.location.pathname") {
        report(node, "Use the router location so a blocked Back cannot unmount the current page");
      }
      if (ts.isJsxOpeningElement(node) || ts.isJsxSelfClosingElement(node)) {
        const tag = node.tagName.getText();
        if (nativeControls.has(tag)) report(node, `Use a shared component for <${tag}>`);
        for (const prop of node.attributes.properties) {
          if (!ts.isJsxAttribute(prop)) continue;
          const name = prop.name.getText();
          if (tag === "Input" && name === "type" && /["'](date|time|month|week|datetime-local)["']/.test(prop.getText())) {
            report(prop, "Use DatePicker or DateTimePicker");
          }
          if (name === "onClick" && (/^(div|span|img|li|svg)$/.test(tag) || tag.endsWith("Icon"))) {
            // The media viewer has a non-control surface for backdrop gestures.
            if (file === "components/PreviewImageDialog.tsx" && prop.initializer?.getText() === "{handleBackdropClick}") continue;
            report(node, "Use Button or Action for an interactive control");
          }
        }
      }
      ts.forEachChild(node, visit);
    }
    visit(source);
  }
  assert.deepEqual(violations, []);
});
