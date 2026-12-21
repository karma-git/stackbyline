import { useRef, useState } from "react";
import * as Dialog from "@radix-ui/react-dialog";
import { Camera, Search, Upload, X } from "lucide-react";
import { type User, mutate, notify, useSession } from "./api";
import { Avatar } from "./art";
import { Button } from "./ui";

async function gravatar(email: string) {
  const bytes = new TextEncoder().encode(email.trim().toLowerCase());
  const digest = await crypto.subtle.digest("SHA-256", bytes);
  const hash = Array.from(new Uint8Array(digest), (b) =>
    b.toString(16).padStart(2, "0"),
  ).join("");
  const response = await fetch(
    "https://gravatar.com/avatar/" + hash + "?s=160&d=404&r=g",
    {
      credentials: "omit",
      referrerPolicy: "no-referrer",
      redirect: "error",
      cache: "no-store",
      signal: AbortSignal.timeout(8000),
    },
  ).catch(() => {
    throw Error("Could not reach Gravatar. Try again or upload an image.");
  });
  if (response.status === 404)
    throw Error(
      "No public Gravatar found. Check the email or upload an image.",
    );
  if (!response.ok) throw Error("Gravatar is unavailable. Try again later.");
  return response.blob();
}

// Use the same crop for the preview and the upload. Neither contains the original metadata.
async function crop(file: Blob) {
  if (
    !["image/png", "image/jpeg", "image/webp", "image/gif"].includes(
      file.type,
    ) ||
    file.size > 5 * 1024 * 1024
  )
    throw Error("Use a PNG, JPEG, WebP or GIF up to 5 MiB.");
  const image = await createImageBitmap(file).catch(() => {
    throw Error("Could not read this image.");
  });
  const canvas = document.createElement("canvas");
  canvas.width = canvas.height = 160;
  try {
    const ctx = canvas.getContext("2d")!;
    ctx.fillStyle = "#fff";
    ctx.fillRect(0, 0, 160, 160);
    const side = Math.min(image.width, image.height);
    ctx.drawImage(
      image,
      (image.width - side) / 2,
      (image.height - side) / 2,
      side,
      side,
      0,
      0,
      160,
      160,
    );
  } finally {
    image.close();
  }
  return canvas;
}

export function AvatarEditor({ user }: { user: User }) {
  const [open, setOpen] = useState(false);
  return (
    <Dialog.Root open={open} onOpenChange={setOpen}>
      <Dialog.Trigger
        className="photo-trigger"
        aria-label="Change profile picture"
        title="Change profile picture"
      >
        <Avatar id={user.id} src={user.avatar} size={66} />
        <span>
          <Camera size={15} />
        </span>
      </Dialog.Trigger>
      <Dialog.Portal>
        <Dialog.Overlay className="scrim" />
        <Dialog.Content className="photo-dialog">
          <PhotoForm user={user} close={() => setOpen(false)} />
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  );
}

function PhotoForm({ user, close }: { user: User; close: () => void }) {
  const { features } = useSession();
  const file = useRef<HTMLInputElement>(null);
  const email = useRef<HTMLInputElement>(null);
  const [preview, setPreview] = useState<HTMLCanvasElement | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  async function run(action: () => Promise<void>) {
    setError("");
    setBusy(true);
    try {
      await action();
    } catch (e) {
      setError(
        e instanceof Error ? e.message : "Could not update the picture.",
      );
    } finally {
      setBusy(false);
    }
  }
  async function pick(source: Blob | Promise<Blob>) {
    setPreview(null);
    const picture = await crop(await source);
    setPreview(picture);
    if (email.current) email.current.value = "";
  }
  async function save(remove: boolean) {
    if (remove) {
      await mutate("me/avatar", undefined, "DELETE");
    } else if (preview) {
      const jpeg = await new Promise<Blob>((resolve, reject) =>
        preview.toBlob(
          (b) =>
            b ? resolve(b) : reject(Error("Could not encode the picture.")),
          "image/jpeg",
          0.94,
        ),
      );
      await mutate("me/avatar", jpeg);
    } else return;
    notify(remove ? "Profile picture removed" : "Profile picture saved");
    close();
  }
  return (
    <>
      <div className="flex items-center justify-between">
        <Dialog.Title>Profile picture</Dialog.Title>
        <Dialog.Close aria-label="Close" className="p-1">
          <X size={20} />
        </Dialog.Close>
      </div>
      <Dialog.Description className="photo-note">
        Choose a picture for {user.name}.
      </Dialog.Description>
      <div className="flex items-center gap-5 my-5">
        {preview ? (
          <img
            src={preview.toDataURL()}
            width={84}
            height={84}
            className="rounded-full"
            alt="New profile picture preview"
          />
        ) : (
          <Avatar id={user.id} src={user.avatar} size={84} />
        )}
        <div>
          <input
            hidden
            ref={file}
            type="file"
            accept="image/jpeg,image/png,image/webp,image/gif"
            onChange={(e) => {
              const image = e.target.files?.[0];
              e.target.value = "";
              if (image) void run(() => pick(image));
            }}
          />
          <Button
            variant="outline"
            disabled={busy}
            onClick={() => file.current?.click()}
          >
            <Upload />
            Upload photo
          </Button>
          <small className="block mt-2">Up to 5 MiB · Cropped to fit</small>
        </div>
      </div>
      {features.gravatar && (
        <form
          className="photo-lookup"
          onSubmit={(e) => {
            e.preventDefault();
            if (!busy) void run(() => pick(gravatar(email.current!.value)));
          }}
        >
          <label htmlFor="gravatar-email" className="font-semibold">
            Import from Gravatar
          </label>
          <div className="flex items-center gap-2 my-2">
            <input
              type="email"
              placeholder="you@example.com"
              autoComplete="off"
              className="field min-w-0"
              id="gravatar-email"
              ref={email}
              required
              maxLength={254}
              aria-describedby="photo-privacy"
              disabled={busy}
              onChange={() => {
                setError("");
                setPreview(null);
              }}
            />
            <Button variant="outline" disabled={busy}>
              <Search />
              Find
            </Button>
          </div>
          <small id="photo-privacy" className="block">
            Find sends a hash of your email to Gravatar. We save only the
            picture you choose.
          </small>
        </form>
      )}
      {error && (
        <p role="alert" className="text-sm mt-3 text-error">
          {error}
        </p>
      )}
      <div className="flex items-center justify-end flex-wrap gap-2 mt-5">
        {user.avatar && (
          <Button
            variant="ghost"
            className="mr-auto"
            disabled={busy}
            onClick={() => run(() => save(true))}
          >
            Remove
          </Button>
        )}
        <Dialog.Close asChild>
          <Button variant="outline">Cancel</Button>
        </Dialog.Close>
        <Button
          disabled={busy || !preview}
          onClick={() => run(() => save(false))}
        >
          {busy ? "Working…" : "Save photo"}
        </Button>
      </div>
    </>
  );
}
