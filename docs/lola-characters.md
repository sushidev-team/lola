# Drawing and animating a Lola manager

Start with the six characters in [the sprite atlas](../desktop/frontend/src/lib/components/work/lola-sprites.webp). The [Work components](../desktop/frontend/src/lib/components/work/) share one rig across the sidebar, editor, thread and header. A specialist needs a new outfit only when the existing six cannot express the job.

## Character design

- Draw the same friendly, right-facing Lola in three-quarter view. Keep the red hair, warm complexion, expressive dark eyes, rounded features and chunky shoes. Change the hairstyle or headwear to give each role a readable silhouette.
- Use a transparent 256 × 256 cell. Keep a little space above the head and below the shoes. Aim for a head about 85 units high, shoulders 48 units apart and soles near y = 242. Check the silhouette at 44 px before adding small details.
- Use crisp pixel clusters for hair and face. Match the rig’s dark plum outline (#180f1e, 4 units), rounded joins and flat cel shading. Choose one signature color, a darker fold color, trousers and shoes. Test against light and dark themes.
- Give her one clear working gesture. Pick an object recognizable without text or color, using roughly 36–50 units for the main shape. Keep the eyes visible, attach the object to the grip and leave room for the entire sweep.

| Manager | Working gesture | Cue at small sizes |
| --- | --- | --- |
| Delivery | Sprint to the right | Speed lines trail to the left |
| Triage | Pick up and file tickets in matching trays | Coral and blue trays |
| Release watch | Raise a release flag | Checked pennant |
| Quality | Nod and tick a checklist | Large checkmark |
| Debugging | Crouch and sweep a magnifier | Round lens with a glint |
| Architecture | Sketch a house on a drawing board | White lines on blue |

## Rig and timing

1. Keep the shared idle breathing, thinking tilt and completion hop. Put the unique action in the working branch of `stance` in `rig.ts`. Use elapsed seconds, periodic functions and a clear preparation, action and recovery. Let the motion settle back into a balanced pose. The editor previews about one second of work by default. Allow time for longer sequences such as sorting both colors or finishing the house.
2. The hip is the origin. Positive rotation swings a downward limb left. Elbow angles are relative to shoulders and knee angles relative to hips. Keep angles continuous across loop boundaries. During a right-facing run, extend the planted leg as the foot travels left relative to the body. Fold the knee while the foot returns right. Swing the opposite arm forward.
3. Return target angles. Let `step` carry joint velocity across interruptions. The neck follows the torso with a softer spring. Use `reach` for floor contact and `lift` only for intentional flight. Keep a single rig mounted throughout the transition.
4. In `LolaRig.svelte`, attach tools at the wrist inside the forearm transform, before the hand is drawn. Counter-rotate by the sum of spine, shoulder and elbow angles for upright objects. For contact with a surface, use the shared timeline and two-bone grip solver in `desk.ts`. Keep the wrist between 3 and 59 units from the shoulder. Drive both pencil and stroke from one point. When placing an object, separate its position from the hand after release. Check front-to-back drawing order, especially near the face.
5. Keep secondary effects inside the reduced-motion media query. Give reduced-motion users a legible still pose. Paused and offscreen characters should consume no animation frames. Activity comes from `lola.ts`. A hover preview must never trigger actual work.

## Adding a role

- Append a row to the transparent, four-column atlas in idle, working, thinking, done order. The rig samples the first head. In `LolaRig.svelte` update the atlas height, neck anchor (atlas coordinates), hair polygon (cell coordinates), four palette entries and clothing details. Check for stray pixels from adjacent cells.
- Append to `outfits` in `lola.ts`. Existing avatar IDs are persisted as row index plus one, and zero means automatic. Preserve row order and existing name mappings. Keep the neutral custom rig separate from the atlas rows.
- Add an explicit role matcher, a profile in `profiles.ts`, a working pose and a tool or effect. Update the avatar upper bound in `internal/work/change.go` and test saving and reopening the new ID. Keep the editor and sidebar previews aligned.
- From `desktop/frontend`, run `npm test -- --maxWorkers=2 WorkWorkspace rig.test desk.test` and `npm run check`. Add a motion test for the defining gesture. Check 30, 60 and 120 Hz, rapid interruptions, pause, reduced motion and keyboard focus. Inspect all four states at 44 and 72 px, then enlarge to 170 px to catch gaps, clipping and sliding feet.

## Animation baseline

![Six managers with idle, two action samples, thinking, completion, joint overlays and small previews](lola-animation-baseline.png)

From `desktop/frontend`, start `npm run dev` and open `/lola-baseline.html` on the Vite server. Capture the viewport at 1100 × 1000 CSS pixels, device scale 1, to update this image. Add two representative working times in seconds to the gallery for each new role. The gallery freezes target poses and disables CSS motion. Check transitions and breathing in the live editor too.

- The mint lines connect the actual SVG transforms. The neck and hip midpoint sit on the spine. The shoulder midpoint stays on that line through a lean. Check the yellow markers against the collar, sleeve seams and waistband.
- Use `skeleton` in `rig.ts` for both rendering and contact calculations. Rotate around the pelvis, with shoulders at (±24, −38), neck at (0, −53) and hips at (±15, 0). Breathe from the waist. Keep the ankle baseline at 224.
- Keep desk targets in pelvis space. Undo the current spine rotation before solving the arm. Check that the pencil follows the emerging lines and each ticket leaves the hand in the matching tray. Draw supports behind the legs with daylight between supports and shoes. Check both small previews for overlaps.

## Automatic characters

A custom name starts a local preview after a 450 ms typing pause. **Creating avatar…** and a ring identify a pending design. The editor remains usable. A pinned avatar, a built-in profile name or a blank name bypasses generation. Unrecognized roles use a neutral wave. Never use a name hash to pick a job.

After a 700 ms pause (1.2 seconds with instructions or appearance preferences), the desktop editor requests a tool-free preview for a new or edited custom design. Rapid changes coalesce and stale replies are ignored. Saving joins a matching in-flight call or reuses its result from the daemon cache (32 designs for up to 30 minutes). Saving without a cached preview queues generation. **Customize** adds optional appearance and motion preferences. **Regenerate** changes the design seed and requests another preview. The model receives that seed, preferences, name and standing instructions. Existing fixed selections remain until customized.

The runtime design guide is [avatar_design.md](../internal/daemon/avatar_design.md). The daemon embeds it for both providers. This works with tool-free calls and requires no separate skill installation. Update the guide alongside the parser and renderer. Never introduce a name-to-costume table. If a brief needs new imagery, try composing it with existing slots first.

Artwork uses the configured draft profile. With profiles disabled, Claude uses Haiku and Codex uses low reasoning effort. Compact tuples describe polygons, boxes, ellipses, strokes and quadratic curves. The daemon checks the coordinate ranges, shape dimensions and point counts. The renderer accepts drawing data only.

Layers use coordinates from −32 to 32. Attach hats and facial details to the neck, clothing to the torso and replacement lower legs to the knee joint. Use fitted glasses or a patch for eyewear. Arbitrary face polygons are ignored, including on older designs, to keep the expression legible. A replacement shin includes the foot and reaches the floor at y=32. Untagged layers belong to the hand prop for compatibility. Keep new subjects in model output without adding name-specific cases.

The local generator draws the character. The daemon stores validated layers and a loop of wrist targets, rotation, lift, spine and neck angles. The first frame holds the prop at rest. The working pose eases through the frames over 2.8 seconds and uses the same wrist solver as the desk scenes. Check the palm anchor, outline and visibility at sidebar size. Paused and reduced-motion views use the resting frame.

Preview and save use the same decoder. It keeps valid gear and shapes, drops invalid layers and replaces invalid poses with the selected gesture or the default presentation. Recovery runs locally without another model call. Replies over 16 KiB or 24 layers, unreadable JSON and designs without usable artwork fail the preview. The editor keeps the local character and offers **Retry preview**. Errors exclude the raw reply.

Unchanged saves reuse the scene. Changing the name, instructions or manager provider replaces it. After failed or interrupted generation, the next settings save retries. The baseline gallery exercises the offline generator without provider calls.

`character.ts` maps the name and brief to a base motion, tool and numeric seed. Only these values reach the worker. The worker calls `figure.ts` to draw the complete character as layers of vector paths. The seed varies the silhouette, hair, face, eyes, smile, clothing cut, limbs, hands and footwear. The generated head uses no atlas image. The standing brief influences the job and action, while the name keeps the character recognizable. The same joint anchors, motion curves and work props connect stock and procedural characters. Job-specific gear may change with the brief. The shared cache holds up to 64 completed designs in memory. A worker error or timeout uses the same generator on the UI thread. Keep the recipe deterministic so a reopened manager matches its previous appearance.

For new tools, start with the existing stance and add any contact motion in `desk.ts`. Updater uses the overalls rig and a ratchet. The socket remains at (94, −27) and the hand follows a 35-unit handle. Test grip contact throughout the cycle in `character.test.ts`. Check the editor and sidebar together, including a regeneration while a preview is pending.

### Whole-body designs

Open `/lola-baseline.html?forms` to compare mechanical, spectral, winged, aquatic and space designs. This gallery uses fixed combinations and poses. The model chooses head, torso, arms, legs, back, gesture, effect and palette independently. Legacy forms expand into these parts in `scene.ts`. Custom art remains available for unusual props and details. A new silhouette should change the outline at 44 px, keep the head attached through the jump and respect reduced motion. Keep the rig, validated choices and provider instructions in sync.

Short responses can omit polygon layers and frame arrays. The daemon expands motion names to validated wrist and spine targets. Explicit frames still work. Two previews can overlap so a stale request need not block the newest draft.

![Whole-body examples at sidebar and editor sizes](lola-forms.png)

### Accessory baseline

Open `/lola-baseline.html?gear` to review fitted gear in every pose at 44, 72 and 132 px. The examples are fixtures. The model picks independent pieces and colors for each manager. Keep the choices in `avatar_design.md`, the validation in `internal/work/avatar.go` and the drawings in `Accessories.svelte` aligned. A custom badge, handheld item, headpiece or shin can accompany fitted gear. Drawn hats, props and back pieces override stock pieces in the same slot. Shoulder and cuff details follow both arms. Verify hand contact, clear eyes, boot contrast and hat clearance in the jump.

The last three rows show facial hair on different outfits. Use `beard` for a long or short beard or a moustache. `beardColor` defaults to silver white. `hatColor` defaults to the cloth color. Both overrides accept six-digit hex colors. Paint facial hair on the neck joint behind the smile and below the eyes. The long beard tilts slightly against the head rotation. A replacement head hides facial hair and headwear.

The `pointed` hat reserves extra space above the head in every pose so a jump never changes the scale. The `cloak` drapes over the hips and leaves the boots visible. The `walkingStaff` pivots at the palm and leans away as the wrist rises. Keep its long shaft in hand during any gesture, including throws. Check that the tip clears the brim at full reach. Capture this gallery at 1130 × 2152 CSS pixels with device scale 1.

Existing saved designs keep their appearance. Use **Customize → Regenerate** to request a new combination or describe the changes in **Appearance and motion**.

![Fitted Lola accessories in motion and at sidebar size](lola-accessories.png)

### Reviewing new designs

The first four rows of the forms gallery exercise new combinations. The remaining rows check compatibility. The gallery verifies renderer behavior only. To assess generation quality, also try previously unseen names in the editor. Hide the labels and check whether the main visual cue remains recognizable at 44 px. Test an abstract responsibility, a profession without a fitted tool and a concrete object. Regenerate once and check that the design varies but the cue survives. A provider call can incur costs.

### Generated character baseline

Open `/lola-baseline.html?custom` with the same viewport as the stock gallery. Inspect the generated faces, hair attachment, sleeves, wrist contact and feet at rest and through both work samples. The completion pose has a separate expression. Compare names within a role using `character.test.ts` to check that changes affect geometry independently of color.

![Generated Lola characters in all poses and both preview sizes](lola-generated-characters.png)
