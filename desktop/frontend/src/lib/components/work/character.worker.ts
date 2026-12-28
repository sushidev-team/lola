import { generateCharacter } from "./character";

self.onmessage = ({ data }: MessageEvent<string>) => {
  self.postMessage(generateCharacter(data));
};
