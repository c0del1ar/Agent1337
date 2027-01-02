import { Browser, Events } from "@wailsio/runtime";
import * as methods from "../../../bindings/agent1337/app";
import { installDesktop } from "./transport";

export function installNativeDesktop() {
  installDesktop({
    methods,
    listen: (name, receive) => Events.On(name, event => receive(event.data)),
    openURL: url => Browser.OpenURL(url),
  });
}
