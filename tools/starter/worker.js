// Load only the embedded engine. No fetch, filesystem input or port binding.
self.onmessage = async ({ data }) => {
  try {
    const packed = atob(data.engine);
    const bytes = new Uint8Array(packed.length);
    for (let i = 0; i < bytes.length; i++) bytes[i] = packed.charCodeAt(i);
    const stream = new Response(bytes).body.pipeThrough(
      new DecompressionStream("gzip"),
    );
    const runtime = new Go();
    const { instance } = await WebAssembly.instantiate(
      await new Response(stream).arrayBuffer(),
      runtime.importObject,
    );
    runtime.run(instance).catch(() => self.postMessage({ failed: true }));
    const result = self.hatchRender(data.draft, lockedModules);
    self.postMessage(result, result.archive ? [result.archive.buffer] : []);
  } catch {
    self.postMessage({ failed: true });
  }
};
