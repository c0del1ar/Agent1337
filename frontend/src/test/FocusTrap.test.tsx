import { describe, it, expect } from "vitest";
import { useRef, useState } from "react";
import { render, fireEvent } from "@testing-library/react";
import { focusableWithin, useFocusTrap } from "../lib/focusTrap";

// Overlay yang tampak modal tapi tidak menahan fokus membuat keyboard
// user bisa men-Tab ke UI di belakangnya dan menekan Enter pada tombol
// yang tidak terlihat. Test di bawah menegakkan tiga janji trap: fokus
// masuk, Tab berputar di dalam, dan fokus kembali saat ditutup.

function Harness({ onClosed }: { onClosed?: () => void }) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement | null>(null);
  useFocusTrap(ref, open);

  return (
    <div>
      <button type="button" onClick={() => setOpen(true)}>
        Open dialog
      </button>
      {open && (
        <div ref={ref} role="dialog" aria-modal="true" tabIndex={-1}>
          <button type="button" onClick={() => { setOpen(false); onClosed?.(); }}>
            First
          </button>
          <button type="button">Middle</button>
          <button type="button">Last</button>
        </div>
      )}
    </div>
  );
}

describe("focusableWithin", () => {
  it("returns focusable elements in DOM order and skips disabled/hidden", () => {
    const root = document.createElement("div");
    root.innerHTML = `
      <button>a</button>
      <button disabled>b</button>
      <input />
      <div tabindex="-1">c</div>
      <a href="#x">d</a>
    `;
    const got = focusableWithin(root).map((el) => el.tagName.toLowerCase());
    expect(got).toEqual(["button", "input", "a"]);
  });

  it("skips hidden subtrees and closed disclosures while leaving summaries reachable", () => {
    const root = document.createElement("div");
    root.innerHTML = `
      <div hidden><button>Hidden</button></div>
      <div inert><button>Inert</button></div>
      <fieldset disabled><input></fieldset>
      <details><summary>Summary</summary><button>Closed</button></details>
      <details open><summary>Expanded</summary><button>Visible</button></details>
    `;
    expect(focusableWithin(root).map((el) => el.textContent)).toEqual(["Summary", "Expanded", "Visible"]);
  });

  it("returns an empty list for a null root", () => {
    expect(focusableWithin(null)).toEqual([]);
  });
});

describe("useFocusTrap", () => {
  it("focuses the dialog itself so its label is announced", () => {
    const { getByText, getByRole } = render(<Harness />);
    fireEvent.click(getByText("Open dialog"));
    expect(document.activeElement).toBe(getByRole("dialog"));
  });

  it("moves into the first control on Tab from the dialog container", () => {
    const { getByText, getByRole } = render(<Harness />);
    fireEvent.click(getByText("Open dialog"));

    fireEvent.keyDown(getByRole("dialog"), { key: "Tab" });
    expect(document.activeElement).toBe(getByText("First"));
  });

  it("moves into the last control on Shift+Tab from the dialog container", () => {
    const { getByText, getByRole } = render(<Harness />);
    fireEvent.click(getByText("Open dialog"));

    fireEvent.keyDown(getByRole("dialog"), { key: "Tab", shiftKey: true });
    expect(document.activeElement).toBe(getByText("Last"));
  });

  it("wraps Tab from the last control to the first", () => {
    const { getByText } = render(<Harness />);
    fireEvent.click(getByText("Open dialog"));

    const last = getByText("Last");
    last.focus();
    fireEvent.keyDown(document, { key: "Tab" });

    expect(document.activeElement).toBe(getByText("First"));
  });

  it.each([
    { key: "Tab" },
    { key: "Unidentified", code: "Tab" },
  ])("wraps Shift+Tab from the first control to the last for %j", (tab) => {
    const { getByText } = render(<Harness />);
    fireEvent.click(getByText("Open dialog"));

    const first = getByText("First");
    first.focus();
    fireEvent.keyDown(document, { ...tab, shiftKey: true });

    expect(document.activeElement).toBe(getByText("Last"));
  });

  it("leaves focus alone in the middle of the dialog", () => {
    const { getByText } = render(<Harness />);
    fireEvent.click(getByText("Open dialog"));

    const middle = getByText("Middle");
    middle.focus();
    fireEvent.keyDown(document, { key: "Tab" });

    // Trap tidak memindahkan fokus; browser yang melanjutkan ke elemen
    // berikutnya, jadi fokus harus tetap di tempat saat event ini.
    expect(document.activeElement).toBe(middle);
  });

  it("restores focus to the trigger when the dialog closes", () => {
    const { getByText, getByRole, queryByRole } = render(<Harness />);
    const trigger = getByText("Open dialog");
    // Browser memfokuskan tombol saat diklik; jsdom tidak, jadi fokus
    // dinyatakan eksplisit supaya test menguji jalur yang sama.
    trigger.focus();
    fireEvent.click(trigger);
    expect(document.activeElement).toBe(getByRole("dialog"));

    fireEvent.click(getByText("First"));
    expect(queryByRole("dialog")).toBeNull();
    expect(document.activeElement).toBe(trigger);
  });
});
