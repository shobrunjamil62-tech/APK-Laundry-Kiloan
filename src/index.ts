import { Container, getContainer } from "@cloudflare/containers";

export class LaundryContainer extends Container {
  defaultPort = 8080;
  sleepAfter = "10m";
}

export default {
  async fetch(request: Request, env: Env): Promise<Response> {
    const container = getContainer(env.LAUNDRY_CONTAINER);
    return container.fetch(request);
  },
};
