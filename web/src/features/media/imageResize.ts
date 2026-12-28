export const MAX_IMAGE_EDGE_PX = 1600;
export const THUMB_EDGE_PX = 320;

export function fitWithinMaxEdge(width: number, height: number, maxEdge: number): { width: number; height: number } {
  if (width <= 0 || height <= 0) return { width: 1, height: 1 };
  const longest = Math.max(width, height);
  if (longest <= maxEdge) {
    return { width: Math.round(width), height: Math.round(height) };
  }
  const scale = maxEdge / longest;
  return {
    width: Math.max(1, Math.round(width * scale)),
    height: Math.max(1, Math.round(height * scale)),
  };
}

export interface ResizedPhoto {
  full: Blob;
  thumb: Blob;
}

async function renderToJpeg(img: ImageBitmap | HTMLImageElement, width: number, height: number, quality: number): Promise<Blob> {
  const canvas = document.createElement('canvas');
  canvas.width = width;
  canvas.height = height;
  const ctx = canvas.getContext('2d');
  if (!ctx) {
    throw new Error('Canvas 2D context unavailable');
  }
  ctx.drawImage(img, 0, 0, width, height);
  return new Promise<Blob>((resolve, reject) => {
    canvas.toBlob(
      (blob) => (blob ? resolve(blob) : reject(new Error('Image encode failed'))),
      'image/jpeg',
      quality,
    );
  });
}

/**
 * Resizes a photo to 1600 px longest edge + 320 px thumbnail via canvas,
 * stripping EXIF metadata in the process (§6.8). Location is sent separately.
 */
export async function resizePhotoWithThumb(file: Blob): Promise<ResizedPhoto> {
  const bitmap = await createImageBitmap(file);
  try {
    const fullSize = fitWithinMaxEdge(bitmap.width, bitmap.height, MAX_IMAGE_EDGE_PX);
    const thumbSize = fitWithinMaxEdge(bitmap.width, bitmap.height, THUMB_EDGE_PX);
    const [full, thumb] = await Promise.all([
      renderToJpeg(bitmap, fullSize.width, fullSize.height, 0.82),
      renderToJpeg(bitmap, thumbSize.width, thumbSize.height, 0.72),
    ]);
    return { full, thumb };
  } finally {
    bitmap.close();
  }
}
