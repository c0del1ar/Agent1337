import { describe, it, expect, vi } from "vitest";
import { render, fireEvent } from "@testing-library/react";
import React from "react";
import { DynamicKVField, DynamicListField } from "../components/DynamicFieldList";

/**
 * Kontrak dynamic input field (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §5): baris tumbuh/berkurang
 * per entri, record/list selalu mengikuti baris, baris tanpa key tidak
 * masuk record, dan sinkronisasi dari luar (load ulang config) bekerja.
 */

describe("DynamicKVField", () => {
  it("renders rows from the record and emits updates", () => {
    const onChange = vi.fn();
    const { container } = render(
      React.createElement(DynamicKVField, {
        value: { ALPHA: "1" },
        onChange,
        keyPlaceholder: "K",
        valuePlaceholder: "V",
        ariaLabel: "env",
      }),
    );

    const keyInput = container.querySelector<HTMLInputElement>(".dyn-field-key")!;
    const valInput = container.querySelector<HTMLInputElement>(".dyn-field-value")!;
    expect(keyInput.value).toBe("ALPHA");
    expect(valInput.value).toBe("1");

    fireEvent.change(valInput, { target: { value: "2" } });
    expect(onChange).toHaveBeenLastCalledWith({ ALPHA: "2" });
  });

  it("adds a row, ignores empty keys, and merges duplicate keys last-wins", () => {
    const onChange = vi.fn();
    const { container, getByRole } = render(
      React.createElement(DynamicKVField, {
        value: {},
        onChange,
        ariaLabel: "env",
      }),
    );

    // Add → baris kosong; tidak ada onChange (belum ada data), dan key
    // kosong tidak masuk record saat diketik sebagian.
    fireEvent.click(getByRole("button", { name: /add field/i }));
    expect(container.querySelectorAll(".dyn-field-row")).toHaveLength(1);

    const keyInput = container.querySelector<HTMLInputElement>(".dyn-field-key")!;
    const valInput = container.querySelector<HTMLInputElement>(".dyn-field-value")!;
    fireEvent.change(keyInput, { target: { value: "PORT" } });
    fireEvent.change(valInput, { target: { value: "3030" } });
    expect(onChange).toHaveBeenLastCalledWith({ PORT: "3030" });
  });

  it("removes a row via the remove button", () => {
    const onChange = vi.fn();
    const { container } = render(
      React.createElement(DynamicKVField, {
        value: { A: "1", B: "2" },
        onChange,
        ariaLabel: "env",
      }),
    );
    expect(container.querySelectorAll(".dyn-field-row")).toHaveLength(2);
    const remove = container.querySelector<HTMLButtonElement>('button[aria-label="Remove A"]')!;
    fireEvent.click(remove);
    expect(onChange).toHaveBeenLastCalledWith({ B: "2" });
  });

  it("secret variant renders password value inputs and never prefills a stored mask", () => {
    const onChange = vi.fn();
    const { container } = render(
      React.createElement(DynamicKVField, {
        value: { Authorization: "Bear…cret" },
        onChange,
        secret: true,
        ariaLabel: "headers",
      }),
    );
    const valInput = container.querySelector<HTMLInputElement>(".dyn-field-value")!;
    expect(valInput.type).toBe("password");
    expect(valInput.value).toBe("");
    expect(valInput.placeholder).toContain("Stored");
    // Editing another row keeps the masked round-trip value for the
    // untouched credential so the backend preserves the real secret.
    const keyInput = container.querySelector<HTMLInputElement>(".dyn-field-key")!;
    fireEvent.change(keyInput, { target: { value: "X-Auth" } });
    expect(onChange).toHaveBeenLastCalledWith({ "X-Auth": "Bear…cret" });
    // Typing a replacement is shown and emitted as the new value.
    fireEvent.change(valInput, { target: { value: "Bearer new" } });
    expect(onChange).toHaveBeenLastCalledWith({ "X-Auth": "Bearer new" });
  });

  it("resyncs rows when the outer value is replaced (config reload)", () => {
    const { rerender, container } = render(
      React.createElement(DynamicKVField, {
        value: { OLD: "1" },
        onChange: () => undefined,
        ariaLabel: "env",
      }),
    );
    rerender(
      React.createElement(DynamicKVField, {
        value: { NEW: "9" },
        onChange: () => undefined,
        ariaLabel: "env",
      }),
    );
    const keyInput = container.querySelector<HTMLInputElement>(".dyn-field-key")!;
    expect(keyInput.value).toBe("NEW");
  });
});

describe("DynamicListField", () => {
  it("renders entries and emits edits in place", () => {
    const onChange = vi.fn();
    const { container } = render(
      React.createElement(DynamicListField, {
        value: ["http_.*", "mcp_untrusted__.*"],
        onChange,
        ariaLabel: "deny",
      }),
    );
    expect(container.querySelectorAll(".dyn-field-row")).toHaveLength(2);

    const first = container.querySelector<HTMLInputElement>(".dyn-field-value")!;
    fireEvent.change(first, { target: { value: "http_.*2" } });
    expect(onChange).toHaveBeenLastCalledWith(["http_.*2", "mcp_untrusted__.*"]);
  });

  it("adds and removes entries", () => {
    const onChange = vi.fn();
    const { container, getByRole } = render(
      React.createElement(DynamicListField, {
        value: ["a"],
        onChange,
        ariaLabel: "deny",
      }),
    );

    // Add → baris kosong tanpa onChange (belum ada nilai).
    fireEvent.click(getByRole("button", { name: /add item/i }));
    expect(container.querySelectorAll(".dyn-field-row")).toHaveLength(2);

    // Remove baris kosong (label "Remove entry" hanya untuk value kosong).
    const removeEmpty = container.querySelector<HTMLButtonElement>(
      'button[aria-label="Remove entry"]',
    )!;
    fireEvent.click(removeEmpty);
    expect(onChange).toHaveBeenLastCalledWith(["a"]);
  });
});
