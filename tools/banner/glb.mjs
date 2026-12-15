// A minimal glTF 2.0 writer for the Hatch mesh, embedded images and one clip.
// Buffer offsets and chunk lengths must be aligned to four bytes.
export function makeGLB(name, scale, times) {
  const animation = { name, channels: [], samplers: [] };
  const doc = {
    asset: { version: "2.0", generator: "Hatch · tools/banner" },
    scene: 0,
    scenes: [{ name, nodes: [0] }],
    nodes: [{ name, scale, children: [] }],
    meshes: [],
    materials: [],
    images: [],
    textures: [],
    samplers: [{ magFilter: 9729, minFilter: 9987, wrapS: 33071, wrapT: 33071 }],
    animations: [animation],
    buffers: [{ byteLength: 0 }],
    bufferViews: [],
    accessors: [],
  };
  const buffers = [];
  function align(data, pad = 0) {
    const count = (4 - (data.length % 4)) % 4;
    return count ? Buffer.concat([data, Buffer.alloc(count, pad)]) : data;
  }
  function view(data, target) {
    const buffer = doc.buffers[0];
    const item = { buffer: 0, byteOffset: buffer.byteLength, byteLength: data.byteLength, target };
    const bytes = align(data);
    buffers.push(bytes);
    buffer.byteLength += bytes.length;
    return doc.bufferViews.push(item) - 1;
  }
  function attribute(values, stride, target) {
    const index = target === 34963;
    // glTF reserves the maximum unsigned index for primitive restart.
    if (index && values.some((i) => !Number.isInteger(i) || i < 0 || i >= 65535)) {
      throw Error("Invalid 16-bit mesh index");
    }
    const array = index ? new Uint16Array(values) : new Float32Array(values);
    const item = {
      bufferView: view(Buffer.from(array.buffer), target),
      componentType: index ? 5123 : 5126,
      count: array.length / stride,
      type: stride === 1 ? "SCALAR" : "VEC" + stride,
      min: Array(stride).fill(Infinity),
      max: Array(stride).fill(-Infinity),
    };
    for (let i = 0; i < array.length; i++) {
      if (!Number.isFinite(array[i])) throw Error("Non-finite mesh or keyframe");
      const j = i % stride;
      item.min[j] = Math.min(item.min[j], array[i]);
      item.max[j] = Math.max(item.max[j], array[i]);
    }
    return doc.accessors.push(item) - 1;
  }
  const input = attribute(times, 1);
  function material(label, image) {
    const [header, data] = image.split(",");
    const mimeType = header.split(";")[0].slice(5);
    const bufferView = view(Buffer.from(data, "base64"));
    const source = doc.images.push({ name: label, mimeType, bufferView }) - 1;
    const index = doc.textures.push({ sampler: 0, source }) - 1;
    return (
      doc.materials.push({
        name: label,
        pbrMetallicRoughness: {
          baseColorFactor: [0.005, 0.003, 0.004, 1],
          metallicFactor: 0.18,
          roughnessFactor: 0.72,
        },
        emissiveTexture: { index },
        emissiveFactor: [1, 1, 1],
      }) - 1
    );
  }
  function part(label, sections, frames) {
    const primitives = sections.map(({ positions, normals, uvs, indices, material }) => ({
      attributes: {
        POSITION: attribute(positions, 3, 34962),
        NORMAL: attribute(normals, 3, 34962),
        TEXCOORD_0: attribute(uvs, 2, 34962),
      },
      indices: attribute(indices, 1, 34963),
      material,
    }));
    const mesh = doc.meshes.push({ name: label, primitives }) - 1;
    const node = doc.nodes.push({ name: label, mesh, ...frames[0] }) - 1;
    doc.nodes[0].children.push(node);
    for (const path of ["translation", "rotation"]) {
      const output = attribute(
        frames.flatMap((frame) => frame[path]),
        frames[0][path].length,
      );
      const sampler = animation.samplers.push({ input, output, interpolation: "LINEAR" }) - 1;
      animation.channels.push({ sampler, target: { node, path } });
    }
  }
  function binary() {
    const json = align(Buffer.from(JSON.stringify(doc)), 32);
    const bin = Buffer.concat(buffers);
    const word = (value) => {
      const b = Buffer.alloc(4);
      b.writeUInt32LE(value);
      return b;
    };
    return Buffer.concat([
      Buffer.from("glTF"),
      word(2),
      word(28 + json.length + bin.length),
      word(json.length),
      Buffer.from("JSON"),
      json,
      word(bin.length),
      Buffer.from("BIN\0"),
      bin,
    ]);
  }
  return { material, part, binary };
}
