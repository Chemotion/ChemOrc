// The dashboard's own question card, file field and field messages, and the
// rule that no component falls back to what the browser draws.
import "@testing-library/jest-dom";
import { render, screen, fireEvent, waitFor } from "@testing-library/svelte";
import { describe, it, expect, vi, afterEach } from "vitest";
import { readFileSync, readdirSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";
import AskDialog from "./components/AskDialog.svelte";
import FileField from "./components/FileField.svelte";
import { ask, askText, asking } from "./state/ask.svelte.js";
import { fieldMessages } from "./util/field-messages.js";

describe("questions", () => {
  it("resolves to true on the action and to false on Cancel and Escape", async () => {
    render(AskDialog);
    const below = vi.fn();
    window.addEventListener("keydown", below);
    let answer = ask("Remove x?", { action: "Remove", role: "delete", title: "Remove Images" });
    expect(await screen.findByRole("dialog", { name: "Remove Images" })).toHaveTextContent("Remove x?");
    expect(screen.getByRole("button", { name: "Remove" })).toHaveClass("btn-delete");
    await fireEvent.click(screen.getByRole("button", { name: "Remove" }));
    expect(await answer).toBe(true);
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());

    answer = ask("Remove x?");
    await fireEvent.click(await screen.findByRole("button", { name: "Cancel" }));
    expect(await answer).toBe(false);

    answer = ask("Remove x?");
    await fireEvent.keyDown(await screen.findByRole("dialog"), { key: "Escape" });
    expect(await answer).toBe(false);
    // the modal below must not close with it
    expect(below).not.toHaveBeenCalled();
    window.removeEventListener("keydown", below);
  });

  it("asks for a text, which must not be empty", async () => {
    render(AskDialog);
    const answer = askText("Encrypted.", { label: "Path", action: "Use" });
    const field = await screen.findByLabelText("Path");
    expect(screen.getByRole("button", { name: "Use" })).toBeDisabled();
    await fireEvent.input(field, { target: { value: " /k " } });
    await fireEvent.click(screen.getByRole("button", { name: "Use" }));
    expect(await answer).toBe("/k");
  });

  it("declines a question that another one replaces", async () => {
    const first = ask("one?");
    const second = ask("two?");
    expect(await first).toBe(false);
    asking.current.answer(true);
    expect(await second).toBe(true);
  });
});

describe("file field", () => {
  it("hands the files over and shows the name it is given", async () => {
    const onfiles = vi.fn();
    const { rerender } = render(FileField, { label: "Key", onfiles });
    expect(screen.getByText("No file chosen")).toBeInTheDocument();
    const file = new File(["x"], "a.pem");
    await fireEvent.change(screen.getByLabelText("Key"), { target: { files: [file] } });
    expect(onfiles).toHaveBeenCalledWith([file]);
    await rerender({ chosen: "a.pem" });
    expect(screen.getByText("a.pem")).toBeInTheDocument();
  });
});

describe("field messages", () => {
  let stop = () => {};
  afterEach(() => {
    stop();
    document.body.innerHTML = "";
  });

  it("says below the field what is missing, until it is changed", async () => {
    document.body.innerHTML = '<form><input id="a" required><input id="b" type="number" min="1" max="9" value="12"></form>';
    stop = fieldMessages();
    expect(document.querySelector("form").reportValidity()).toBe(false);
    expect(screen.getAllByRole("alert").map((n) => n.textContent)).toEqual(["Please fill this in.", "Please enter a number from 1 to 9."]);
    expect(document.activeElement.id).toBe("a");
    document.querySelector("form").reportValidity(); // said once only
    expect(screen.getAllByRole("alert")).toHaveLength(2);
    const a = document.getElementById("a");
    a.value = "x";
    await fireEvent.input(a);
    expect(screen.getAllByRole("alert")).toHaveLength(1);
    expect(a).not.toHaveAttribute("aria-invalid");
  });
});

it("no component uses the browser's dialogs or its file field", () => {
  const lib = dirname(fileURLToPath(import.meta.url));
  const files = [join(lib, "../App.svelte"), ...readdirSync(lib, { recursive: true }).filter((f) => /\.(svelte|js)$/.test(f) && !f.includes(".test.")).map((f) => join(lib, f))];
  const found = [];
  for (const file of files) {
    const text = readFileSync(file, "utf8").replace(/^\s*\/\/.*$/gm, "");
    if (/(?<![\w.])(window\.)?(confirm|prompt|alert)\(/.test(text)) found.push(`${file}: browser dialog`);
    if (/type="file"/.test(text) && !/FileField|WorkspaceExplorer/.test(file)) found.push(`${file}: file field`);
  }
  expect(found).toEqual([]);
});
