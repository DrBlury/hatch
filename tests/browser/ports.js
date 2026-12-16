import { once } from "node:events";
import { createServer } from "node:net";

// Pick distinct loopback ports as late as possible, after compiling the service.
// A saved development port may now belong to a different running project.
export async function servicePorts() {
  const reserved = [];
  try {
    for (let i = 0; i < 2; ++i) {
      const socket = createServer();
      reserved.push(socket);
      socket.listen(0, "127.0.0.1");
      await once(socket, "listening");
    }
    return reserved.map((s) => s.address().port);
  } finally {
    reserved.forEach((s) => s.close());
  }
}
