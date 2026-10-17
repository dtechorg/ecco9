from __future__ import annotations

from unsloc_demo.app import UnslocApiLab


def main() -> None:
    app = UnslocApiLab()
    app.withdraw()
    app.update_idletasks()
    assert app.title().startswith("Unsloc API Lab")
    assert len(app.notebook.tabs()) == 4
    assert app.probe_tree.winfo_exists()
    assert app.endpoint_tree.winfo_exists()
    assert app.chat_response.winfo_exists()
    app.destroy()
    print("GUI smoke test passed: window and 4 feature tabs constructed successfully.")


if __name__ == "__main__":
    main()
