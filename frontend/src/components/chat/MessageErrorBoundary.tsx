import { Component, type ReactNode } from "react";

interface MessageErrorBoundaryProps {
  children: ReactNode;
}

interface MessageErrorBoundaryState {
  hasError: boolean;
}

/**
 * Satu pesan yang gagal dirender tidak boleh menjatuhkan seluruh timeline.
 * Boundary ini membungkus tiap baris riwayat dan tiap kartu elicitation.
 */
export class MessageErrorBoundary extends Component<
  MessageErrorBoundaryProps,
  MessageErrorBoundaryState
> {
  constructor(props: MessageErrorBoundaryProps) {
    super(props);
    this.state = { hasError: false };
  }

  static getDerivedStateFromError() {
    return { hasError: true };
  }

  componentDidCatch(error: Error, info: React.ErrorInfo) {
    console.error("Message render failure:", error, info);
  }

  render() {
    if (this.state.hasError) {
      return (
        <div className="zcode-msg zcode-msg--error">
          <div className="banner banner--error">Unable to display message content.</div>
        </div>
      );
    }
    return this.props.children;
  }
}
