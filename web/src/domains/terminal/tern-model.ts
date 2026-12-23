import {
  Box3,
  Group,
  LoadingManager,
  Mesh,
  MeshStandardMaterial,
  Sphere,
  Texture,
  Vector3,
  type Object3D,
} from "three";
import { GLTFLoader } from "three/examples/jsm/loaders/GLTFLoader.js";
import { MTLLoader } from "three/examples/jsm/loaders/MTLLoader.js";
import { OBJLoader } from "three/examples/jsm/loaders/OBJLoader.js";
import { STLLoader } from "three/examples/jsm/loaders/STLLoader.js";
import { PLYLoader } from "three/examples/jsm/loaders/PLYLoader.js";
import { z } from "zod";
import { mediaType } from "./tern-media-file";
import { modelResource } from "./tern-media";

const references = z.array(z.object({ uri: z.string().optional() })).optional();
const gltfSchema = z.object({ buffers: references, images: references });

function gltfManifest(buffer: ArrayBuffer) {
  const view = new DataView(buffer);
  const binary = view.getUint32(0, true) === 0x46546c67;
  const json = binary
    ? new Uint8Array(buffer, 20, view.getUint32(12, true))
    : new Uint8Array(buffer);
  return gltfSchema.parse(JSON.parse(new TextDecoder().decode(json)));
}

// A model can depend on files beside it. Resolve only those through the
// authenticated reader; the Three loaders must never issue a network request.
export async function loadModel(
  path: string,
  blob: Blob,
  read: (path: string) => Promise<Blob>,
  signal: AbortSignal,
) {
  const directory = path.slice(0, path.lastIndexOf("/") + 1);
  const resources = new Map<string, string>();
  const manager = new LoadingManager();
  const invalid = () => new Error("Invalid model resource");
  let gltf = false;
  manager.setURLModifier((uri) => {
    // GLTFLoader creates its own blob URLs for embedded buffer views. The
    // manifest check below rejects all input blob URL references first.
    if (gltf && (uri.startsWith("blob:") || uri.startsWith("data:")))
      return uri;
    const url = resources.get(uri);
    if (!url) throw invalid();
    return url;
  });
  async function resource(uri: string) {
    if (resources.has(uri)) return;
    const relative = modelResource(uri);
    if (!relative || resources.size >= 64) throw invalid();
    signal.throwIfAborted();
    const file = await read(directory + relative);
    const mime = await mediaType(file, relative);
    signal.throwIfAborted();
    resources.set(uri, URL.createObjectURL(file.slice(0, file.size, mime)));
  }
  const release = () => {
    for (const url of resources.values()) URL.revokeObjectURL(url);
    resources.clear();
  };
  try {
    let model: Object3D;
    if (/\.(ply|stl)$/i.test(path)) {
      const loader = /\.ply$/i.test(path)
        ? new PLYLoader(manager)
        : new STLLoader(manager);
      const geometry = loader.parse(await blob.arrayBuffer());
      if (!geometry.hasAttribute("normal")) geometry.computeVertexNormals();
      model = new Mesh(
        geometry,
        new MeshStandardMaterial({
          vertexColors: geometry.hasAttribute("color"),
        }),
      );
    } else if (/\.obj$/i.test(path)) {
      const text = await blob.text();
      const loader = new OBJLoader(manager);
      const material = /^mtllib\s+(.+)$/im.exec(text)?.[1]?.trim();
      if (material) {
        const relative = modelResource(material);
        if (!relative) throw invalid();
        const prefix = relative.slice(0, relative.lastIndexOf("/") + 1);
        const mtl = await (await read(directory + relative)).text();
        for (const match of mtl.matchAll(
          /^\s*(?:map_\w+|bump|norm)\s+(.+)$/gim,
        )) {
          const texture = match[1]?.trim();
          if (texture) await resource(prefix + texture);
        }
        loader.setMaterials(new MTLLoader(manager).parse(mtl, prefix));
      }
      model = loader.parse(text);
    } else {
      gltf = true;
      const bytes = await blob.arrayBuffer();
      const manifest = gltfManifest(bytes);
      for (const list of [manifest.buffers, manifest.images]) {
        for (const { uri } of list ?? []) {
          if (uri && !uri.startsWith("data:")) await resource(uri);
        }
      }
      model = (await new GLTFLoader(manager).parseAsync(bytes, "")).scene;
    }
    const bounds = new Box3().setFromObject(model);
    const group = new Group();
    group.add(model);
    const size = bounds.getBoundingSphere(new Sphere()).radius;
    if (!Number.isFinite(size) || size <= 0) {
      disposeModel(group);
      throw invalid();
    }
    group.scale.setScalar(1 / size);
    group.position
      .copy(bounds.getCenter(new Vector3()))
      .multiplyScalar(-1 / size);
    return { group, release };
  } catch (error) {
    release();
    throw error;
  }
}

export function disposeModel(model: Object3D) {
  model.traverse((object) => {
    if (!(object instanceof Mesh)) return;
    object.geometry.dispose();
    const materials = Array.isArray(object.material)
      ? object.material
      : [object.material];
    for (const material of materials) {
      for (const texture of Object.values(material)) {
        if (texture instanceof Texture) {
          if (
            typeof ImageBitmap !== "undefined" &&
            texture.image instanceof ImageBitmap
          )
            texture.image.close();
          texture.dispose();
        }
      }
      material.dispose();
    }
  });
}
