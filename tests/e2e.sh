#!/bin/bash
# Drives the development app with folders of its own: bun run test:e2e
# It needs port 5173 and leaves the user's list of folders alone. KEEP=<dir>
# saves screenshots there.
set -u
cd "$(dirname "$0")/.."

work=$(cd "$(mktemp -d /tmp/jinghua-e2e.XXXXXX)" && pwd -P)
export JINGHUA_DATA=$work/data MYGO_AUTOMATION=$work/sock
export JINGHUA_SAVE=$work/exported-workflow.json
export MYGO_AUTOMATION_SESSION=jinghua-e2e-$$
dev=
provider=
cleanup() {
  [ -n "$provider" ] && kill "$provider" 2>/dev/null
  "$work/ma" close >/dev/null 2>&1
  if [ -n "$dev" ]; then kill -INT "$dev" 2>/dev/null; wait "$dev" 2>/dev/null; fi
  rm -rf "$work"
}
trap cleanup EXIT

pics="$work/图片 #1"
export JINGHUA_PICK=$work/more
mkdir -p "$JINGHUA_DATA" "$JINGHUA_PICK" "$pics/sub" "$pics/empty"
# Keep crop coordinates independent of the current application icon.
sips -z 1024 1024 resources/icon.png --out "$work/sample.png" >/dev/null || exit 1
# Each of its own content, as an image that moved is known by it: a PNG may
# have more after its end.
for f in IMG_1 IMG_2 IMG_10 "sub/a&b"; do { cat "$work/sample.png"; echo "$f"; } >"$pics/$f.png"; done
echo "not an image" >"$pics/broken.jpg"
printf '[{"path":"%s","addedAt":"2026-01-01T00:00:00Z"}]' "$pics" >"$JINGHUA_DATA/folders.json"

go build -o "$work/ma" github.com/egoist/mygo/plugins/automation/cmd/mygo-automation || exit 1
GOFLAGS=-tags=e2e go tool mygo dev -background -lang "${LANG_TAG:-zh-Hans}" >"$work/log" 2>&1 &
dev=$!
for _ in $(seq 120); do [ -S "$MYGO_AUTOMATION" ] && break; sleep 0.5; done
"$work/ma" open >/dev/null || { cat "$work/log"; exit 1; }

failed=0
# check <what> <script>: the script's value becomes true within 5 seconds.
check() {
  local got
  for _ in $(seq 25); do
    got=$("$work/ma" eval "$2" 2>&1)
    [ "$got" = true ] && { echo "ok    $1"; return; }
    sleep 0.2
  done
  echo "FAIL  $1: $got"
  failed=1
}
run() { "$work/ma" eval "$1; return ''" >/dev/null || failed=1; }
shot() { if [ -n "${KEEP:-}" ]; then sleep 0.5; "$work/ma" screenshot "$KEEP/$1.png"; fi; }
click_row() { run "[...document.querySelectorAll('.row')].find(r => r.querySelector('.label').textContent === '$1').click()"; }
# open_image <folder> <image>: through the folder's list.
open_image() {
  click_row "$1"
  check "$2 opens from the list of $1" \
    "(() => { const t = [...document.querySelectorAll('.tile')].find(t => t.title === '$2'); t?.dispatchEvent(new MouseEvent('dblclick')); return !!t })()"
}
names="[...document.querySelectorAll('.tile .name')].map(n => n.textContent).join()"
labels="[...document.querySelectorAll('.row .label')].map(l => l.textContent).join()"
hidden="getComputedStyle(document.querySelector('#details')).display === 'none'"

check "the tree opens the first folder, and has only folders" "$labels === '图片 #1,empty,sub'"
check "gallery opens with newest first" "document.querySelector('.sort-order select').value === 'modified'"
run "const s = document.querySelector('.sort-order select'); s.value = 'name'; s.dispatchEvent(new Event('change'))"
check "a folder lists its images, in order" "$names === 'broken.jpg,IMG_1.png,IMG_2.png,IMG_10.png'"
check "images load, a broken one says so" \
  "[...document.querySelectorAll('.tile img')].filter(i => i.naturalWidth === 480).length === 3 && !!document.querySelector('.tile .broken')"
[ "$(find "$JINGHUA_DATA/cache/thumbnails" -type f | wc -l)" -eq 3 ] && echo "ok    thumbnails are kept in the cache" || { echo "FAIL  thumbnails are kept in the cache"; failed=1; }
check "each folder has an outline icon and the open folder has its count" "document.querySelectorAll('.row > .icon-folder').length === 3 && document.querySelector('.row .count').textContent === '4'"
check "the tree starts below the window's controls" \
  "document.querySelector('.row').getBoundingClientRect().top >= (parseFloat(getComputedStyle(document.documentElement).getPropertyValue('--mygo-titlebar-height')) || 0)"
check "a folder shows no details" "$hidden"
shot folder
search_gallery() { run "const s = document.querySelector('.gallery-search input'); s.value = '$1'; s.dispatchEvent(new Event('input'))"; }
search_gallery no-such-photo
check "a search without results can be cleared" "!!document.querySelector('.content .message') && !document.querySelector('.tile') && document.querySelector('.gallery-search input').value === 'no-such-photo'"
search_gallery img_2
check "search matches the filename" "$names === 'IMG_2.png'"
search_gallery ''
run "document.querySelectorAll('.tile')[2].dispatchEvent(new MouseEvent('click', {detail: 1}))"
check "a single click previews the file alongside the grid" "document.querySelector('.inspect-name strong')?.textContent === 'IMG_2.png' && document.querySelector('.inspection dl').textContent.includes('1024 × 1024 px') && document.querySelector('#gallery-selection').textContent === '已选 1 张' && document.querySelectorAll('.tile').length === 4"
check "the three-column gallery fits the default window" "document.querySelector('.grid').scrollWidth <= document.querySelector('.content').clientWidth && document.querySelector('.tile img').width === 220"
shot inspector
run "document.querySelector('.app').style.width = '900px'"
check "the narrow gallery still fits two thumbnails" "document.querySelectorAll('.tile')[1].offsetTop === document.querySelectorAll('.tile')[0].offsetTop && document.querySelector('.gallery-head').scrollWidth <= document.querySelector('.content').clientWidth"
run "document.querySelector('.app').removeAttribute('style')"
run "document.querySelector('.inspection .add-chip').click()"
check "a single selection has a tag picker" "document.querySelector('.inspection .choices').offsetHeight > 0"
run "document.querySelector('.inspection .add-chip').click()"
run "const z = document.querySelector('#gallery-status input'); z.value = 300; z.dispatchEvent(new Event('input'))"
check "zoom changes the grid" "document.querySelector('.tile img').width > 300"
run "const z = document.querySelector('#gallery-status input'); z.value = 180; z.dispatchEvent(new Event('input')); document.querySelector('.inspection footer button:last-child').click()"
check "edit opens from the inspector" "!!document.querySelector('#cancel-edit')"
run "document.querySelector('#cancel-edit').click(); document.querySelector('#back').click()"
click_row empty
run "document.querySelector('#navigation button').click()"
check "back restores the gallery" "$names.includes('IMG_2.png')"
run "document.querySelectorAll('#navigation > button')[1].click()"
check "forward returns to the subfolder" "document.querySelector('.current-path').textContent === 'empty'"
run "document.querySelector('.path-parent').click()"
check "breadcrumb opens the parent" "$names.includes('IMG_2.png')"

open_image '图片 #1' IMG_2.png
check "an image shows itself" "document.querySelector('.stage img').naturalWidth === 1024 && !document.querySelector('.grid')"
run "document.querySelector('#hide-sidebar').click()"
check "the sidebar hides beside an image too" \
  "(() => { const [b, c] = ['main', '#details'].map(s => document.querySelector(s).getBoundingClientRect()); return b.left === 0 && b.right === c.left && c.right === innerWidth && c.width === 260 })()"
shot no-sidebar-image
run "document.querySelector('#show-sidebar').click()"
check "an image shows its details" \
  "!($hidden) && document.querySelector('#dimensions').textContent === '1024 × 1024' && document.querySelector('#details').textContent.includes('IMG_2.png')"
check "the three panes stand side by side" \
  "(() => { const [a, b, c] = ['.sidebar', 'main', '#details'].map(s => document.querySelector(s).getBoundingClientRect()); return a.right <= b.left && b.right <= c.left })()"
check "the panes fill the window, with nothing between them" \
  "(() => { const [a, b, c] = ['.sidebar', 'main', '#details'].map(s => document.querySelector(s).getBoundingClientRect()); return a.left === 0 && a.right === b.left && b.right === c.left && c.right === innerWidth && [a, b, c].every(r => r.top === 0 && r.bottom === innerHeight) })()"
flat="[...document.querySelectorAll('body *')].every(e => { const s = getComputedStyle(e); return (s.borderRadius === '0px' || e.matches('button, .row, .check, .describe-field select, #gallery-status input, .gallery-search, .tile img, .tile .broken, .inspect-versions select, .inspect-name details div, .tag-box, .filter-tag, .tag-color, .tag-colors label, .color-panel *, #tag-manager, #tag-manager :is(input, select), #tag-manager .error, #tag-manager .empty, #comfyui-dialog, .comfyui-prompt, .comfyui-json, #settings, .ai-form :is(input, select, textarea), .model-picker *, .panels :is(.error, .summary, .modes, .empty)')) && s.boxShadow === 'none' && s.backdropFilter !== 'blur' && (!s.backgroundImage.includes('gradient') || e.matches('.color-panel *')) })"
check "only what should be is round, and nothing casts a shadow" "$flat"
round="[...document.querySelectorAll('button, .row')].every(e => getComputedStyle(e).borderRadius === '6px')"
check "buttons and rows are round" "$round"
check "a row is clear of the sidebar's edges" \
  "(() => { const r = document.querySelector('.row[aria-selected=true]').getBoundingClientRect(), t = document.querySelector('#tree').getBoundingClientRect(); return r.left - t.left >= 6 && t.right - r.right >= 6 })()"
shot image
if [ -n "${KEEP:-}" ]; then
  # The dark colors, whatever the system shows now.
  run "const dark = [...document.styleSheets].flatMap(s => [...s.cssRules]).find(r => r.media?.mediaText.includes('dark')).cssRules[0].style; for (const n of dark) document.documentElement.style.setProperty(n, dark.getPropertyValue(n))"
  shot image-dark
  "$work/ma" eval "return 'controls: ' + ['height', 'inset-left'].map(n => getComputedStyle(document.documentElement).getPropertyValue('--mygo-titlebar-' + n)).join(' ')"
  run "document.documentElement.removeAttribute('style')"
fi

run "document.querySelector('.row[aria-selected=true]').dispatchEvent(new KeyboardEvent('keydown', {key: 'ArrowDown', bubbles: true}))"
check "the down key goes to the next folder" "document.querySelector('.content h1').textContent === 'empty' && document.querySelector('.row[aria-selected=true]').title.endsWith('/empty')"
check "a folder without subfolders has nothing to open" "!document.querySelector('.row[aria-selected=true]').matches('[aria-expanded], :has(.twisty .icon)')"

open_image '图片 #1' IMG_1.png
check "the tree marks the image's folder" "document.querySelector('.row[aria-selected=true] .label').textContent === '图片 #1'"
check "an image starts without tags" "document.querySelector('.chips').textContent === '还没有 Tag' && document.querySelector('#tags').hidden"
# The tags to add to an image, as to those selected in a list.
own="[...document.querySelectorAll('.chip .label')].map(l => l.textContent).join()"
own_picked="[...document.querySelectorAll('#details .picked .label')].map(l => l.textContent).join()"
own_choices="[...document.querySelectorAll('#details .choices .label')].map(l => l.textContent).join()"
# create_tags <names>: with the + in an image's details.
create_tags() {
  run "document.querySelector('#details .choices').previousElementSibling.querySelector('.icon-button').click(); const f = document.querySelector('#tag-manager-create form'); f.querySelector('input').value = '$1'; f.requestSubmit()"
  check "$1 can be created in an image's details" "document.querySelector('#tag-manager').open && !document.querySelector('#tag-manager form')"
  run "document.querySelector('#tag-manager').close()"
}
pick_own() { check "$1 is there to pick" "(() => { const c = [...document.querySelectorAll('#details .choices .tag-chip')].find(c => c.title === '$1'); c?.click(); return !!c })()"; }
add_own() { run "document.querySelector('#details .picked').previousElementSibling.querySelector('button').click()"; }
toggle="document.querySelector('#details .disclosure-toggle')"
check "what adds tags is hidden at first" "$toggle.textContent === '添加 Tag' && $toggle.ariaExpanded === 'false' && document.querySelector('#details .choices').offsetHeight === 0"
shot image-collapsed
run "$toggle.click()"
check "its heading shows it" "$toggle.ariaExpanded === 'true' && document.querySelector('#details .choices').offsetHeight > 0"
run "$toggle.click()"
check "and hides it again" "$toggle.ariaExpanded === 'false' && document.querySelector('#details .choices').offsetHeight === 0"
run "$toggle.click()"
check "nothing is there to add at first" "$own_picked === '' && document.querySelector('#details .choices').textContent === '还没有 Tag，点击“+”新建。' && !document.querySelector('#details input')"
create_tags 'cat，蓝色'
check "tags created are there to pick, not added" "$own_choices === '蓝色,cat' && $own === ''"
pick_own cat
pick_own 蓝色
check "those picked are not added yet" "$own_picked === 'cat,蓝色' && $own_choices === '' && $own === ''"
add_own
check "tags are added, several at once" \
  "document.querySelectorAll('.chip').length === 2 && document.querySelectorAll('#tags .tag-chip').length === 2 && $own_picked === '' && $own_choices === '' && document.querySelector('.tag-editor .disclosure .status').textContent === '已给 1 张图片添加 Tag。'"
check "tags and their boxes are round" \
  "[...document.querySelectorAll('.chip, #details .tag-box')].every(e => getComputedStyle(e).borderRadius === '6px')"
check "tags have colors, each its own wherever it shows" \
  "(() => { const colors = s => [...document.querySelectorAll(s)].map(e => e.style.getPropertyValue('--tag')); const a = colors('.chip'), b = colors('#tags .tag-chip'); return a.length === 2 && a[0] !== a[1] && a.join() === b.join() && getComputedStyle(document.querySelector('#tags .tag-chip'), '::before').backgroundColor === getComputedStyle(document.querySelector('.chip')).backgroundColor })()"
check "the sidebar has them one after the other, each with its number after the name" \
  "(() => { const [a, b] = [...document.querySelectorAll('#tags .tag-chip')], [r, t] = [a, b].map(e => e.getBoundingClientRect()); return r.bottom <= t.top && t.left === r.left && a.textContent === '蓝色1' && a.querySelector('.count').getBoundingClientRect().left > a.querySelector('.label').getBoundingClientRect().right })()"
check "the button that exports is hidden for now" "document.querySelector('.details .export').offsetHeight === 0"
run "document.querySelector('.details .export').click()"
check "exporting an image's tags works still" "document.querySelector('.details > .status').textContent === '已导出 1 个 XMP 文件。'"
grep -q '<rdf:li>蓝色</rdf:li>' "$pics/IMG_1.png.xmp" && echo "ok    the XMP file has the tag" || { echo "FAIL  the XMP file has the tag"; failed=1; }
shot tags
mv "$pics/IMG_1.png" "$pics/sub/moved.png"
click_row sub
check "the folder the image moved to shows it" "$names.includes('moved.png') && $labels === '图片 #1,empty,sub'"
run "[...document.querySelectorAll('#tags .tag-chip')].find(r => r.title === 'cat').click()"
check "a tag shows its images, also one that moved" \
  "$hidden && document.querySelector('.content h1').textContent === 'Tag：cat' && [...document.querySelectorAll('.tile .name')].map(n => n.textContent).join() === 'moved.png'"
if [ -n "${KEEP:-}" ]; then
  run "document.querySelector('.tile').style.background = 'var(--hover)'"
  shot tag
  run "document.querySelector('.tile').removeAttribute('style')"
fi
check "images in a list and tags are round" "$round && !!document.querySelector('.tile') && !!document.querySelector('#tags .tag-chip')"
run "document.querySelector('.tile').dispatchEvent(new KeyboardEvent('keydown', {key: 'Enter', bubbles: true}))"
check "an image opened from a tag has its tags" "document.querySelectorAll('.chip').length === 2"
run "document.querySelector('.chip button').click()"
check "a tag is removed" "document.querySelectorAll('.chip').length === 1 && document.querySelectorAll('#tags .tag-chip').length === 1"
check "and is there to pick again" "$own === 'cat' && $own_choices === '蓝色' && $own_picked === ''"
run "document.querySelector('#back').click()"
check "back leads to the tag" "document.querySelector('.content h1').textContent.startsWith('Tag：')"
mv "$pics/sub/moved.png" "$pics/IMG_1.png"

open_image '图片 #1' broken.jpg
check "a broken image says so" "!!document.querySelector('.stage .bad')"

click_row sub
check "a subfolder opens and hides the details" \
  "$hidden && document.querySelectorAll('.tile').length === 1 && $names === 'a&b.png'"
check "the tag is not marked while a folder shows" "!document.querySelector('#tags .tag-chip[aria-pressed=true]')"
run "document.querySelector('.tile').dispatchEvent(new MouseEvent('dblclick'))"
check "a double click in the list opens the image and keeps its folder marked" \
  "document.querySelector('.stage img')?.naturalWidth === 1024 && document.querySelector('.row[aria-selected=true]').title.endsWith('/sub')"
rm "$pics/sub/a&b.png"
run "window.dispatchEvent(new Event('focus'))"
check "an image deleted elsewhere gives way to its folder" "$hidden && !!document.querySelector('.content .message')"

click_row empty
check "an empty folder says so" "document.querySelector('.content .message').textContent.includes('没有图片')"

# The dialog of tags. Now: IMG_1.png has cat.
manager="document.querySelector('#tag-manager')"
managed="[...document.querySelectorAll('.tag-group')].map(g => g.dataset.group + ':' + [...g.querySelectorAll('.tag-chip .label')].map(l => l.textContent).join()).join(' ')"
in_sidebar="[...document.querySelectorAll('#tags .tag-chip')].map(r => r.title + r.querySelector('.count').textContent).join()"
heading="document.querySelector('.content h1').textContent"
# edit <tag>: presses it. press <button>: one of what is being done, by its text or title.
edit() { run "[...document.querySelectorAll('#tag-manager .tag-chip')].find(c => c.dataset.tag === '$1').click()"; }
press() { run "[...document.querySelectorAll('#tag-manager .doing button')].find(b => b.textContent === '$1' || b.title === '$1').click()"; }
# type_in <name> [group]: fills in what is being done, and submits it.
type_in() { run "const f = document.querySelector('#tag-manager form'); f.querySelector('input').value = '$1'; const s = f.querySelector('select'); if (s && '${2:-}') s.value = [...s.options].find(o => o.text === '${2:-}').value; f.requestSubmit()"; }
find_tag() { run "document.querySelector('#tag-search').value = '$1'; document.querySelector('#tag-search').dispatchEvent(new Event('input'))"; }
check "a folder without images can manage tags too" "!!document.querySelector('.sidebar .manage-tags') && !document.querySelector('.content .export')"
open_image '图片 #1' IMG_2.png
create_tags 'Dog，红'
check "a tag that only another image has is there too" "$own_choices === '红,蓝色,cat,Dog'"
pick_own Dog
pick_own 红
add_own
check "those it has are not there to pick" "$own === '红,Dog' && $own_choices === '蓝色,cat'"
check "what adds tags is in line, the button clear of the box" \
  "(() => { const [b, s, p] = ['.picked', '.disclosure .status', '.tagging-row button'].map(q => document.querySelector('#details ' + q).getBoundingClientRect()); return b.left === s.left && b.top - p.bottom >= 4 })()"
shot image-tags
run "document.querySelector('#details .choices').previousElementSibling.querySelector('.icon-button').click()"
edit 蓝色
press 删除
press 删除
check "a tag deleted in the dialog is no longer there" "$own_choices === 'cat' && $managed === ':红,cat,Dog'"
run "document.querySelector('#tag-manager').close()"
check "another image has tags of its own" "$in_sidebar === '红1,cat1,Dog1'"
click_row '图片 #1'
check "tag management is in the sidebar and the filter is at the right" \
  "(() => { const [m, f, c] = ['.sidebar .manage-tags', '#toggle-rightbar', '.content'].map(q => document.querySelector(q).getBoundingClientRect()); return document.querySelector('.manage-tags').title === 'Tag 管理' && document.querySelector('.content .export').offsetWidth === 0 && m.right < c.left && c.right - f.right === 22 })()"
shot manage-button
search_gallery dog
check "search includes tags while filters are closed" "$names === 'IMG_2.png' && document.querySelectorAll('.tag-dots i').length === 2"
run "document.querySelector('.tile').click()"
check "the preview has the same two tags" "document.querySelectorAll('.inspection .chip').length === 2"
run "document.querySelector('.inspection .bar button').click()"
check "closing the inspector clears the selection" "document.querySelector('#rightbar').hidden && !document.querySelector('.tile[aria-pressed=true]')"
search_gallery ''

# The sidebar at the right. IMG_1.png has cat, IMG_2.png has Dog and 红.
filter="document.querySelector('#rightbar')"
filters="[...document.querySelectorAll('.filter-tag')].map(r => r.textContent).join()"
count="document.querySelector('.content > .bar > .muted').textContent"
pick() { run "[...document.querySelectorAll('#filter input')].find(i => i.value === '$1').click()"; }
check "it starts hidden" "$filter.offsetWidth === 0 && document.querySelector('#toggle-rightbar').title === '展开右侧栏'"
run "document.querySelector('#toggle-rightbar').click()"
check "it opens at the right, with the tags of the list" \
  "(() => { const [m, f] = ['main', '#rightbar'].map(q => document.querySelector(q).getBoundingClientRect()); return m.right === f.left && f.right === innerWidth && f.width === 260 && f.height === innerHeight && $filters === '红1,cat1,Dog1' && document.querySelector('#toggle-rightbar').title === '收起右侧栏' })()"
check "nothing is filtered yet" "$count === '4 张图片' && document.querySelector('#clear-filter').hidden && $flat"
pick cat
check "a tag filters the list" "$names === 'IMG_1.png' && $count === '1 / 4 张图片'"
pick 红
check "several show the images with any of them" "$names === 'IMG_1.png,IMG_2.png' && $count === '2 / 4 张图片'"
shot filter
pick all
check "or only those with all of them" "$names === '' && document.querySelector('.content .message').textContent === '没有符合筛选条件的图片。'"
pick cat
pick Dog
check "as the image with both" "$names === 'IMG_2.png'"
run "document.querySelector('.tile').dispatchEvent(new MouseEvent('dblclick'))"
check "an image has its details there instead" "!($hidden) && $filter.offsetWidth === 0 && document.querySelector('#details').getBoundingClientRect().right === innerWidth"
run "[...document.querySelectorAll('.chip')].find(c => c.textContent.startsWith('Dog')).querySelector('button').click()"
check "a tag is taken off it" "document.querySelectorAll('.chip').length === 1"
run "document.querySelector('#back').click()"
check "back in the list, the filter goes on, with the tags of now" "$filter.offsetWidth === 260 && $filters === '红1,cat1,Dog0' && $names === ''"
open_details="[...document.querySelectorAll('#filter input:checked')].map(i => i.value).join()"
check "and what was selected still is" "$open_details === 'all,红,Dog'"
run "document.querySelector('#clear-filter').click()"
check "it is cleared" "$names === 'broken.jpg,IMG_1.png,IMG_2.png,IMG_10.png' && $filters === '红1,cat1' && document.querySelector('#clear-filter').hidden"
open_image '图片 #1' IMG_2.png
pick_own Dog
add_own
check "the tag is given again" "document.querySelectorAll('.chip').length === 2"
click_row '图片 #1'
check "and is there to filter by" "$filters === '红1,cat1,Dog1'"
pick any
pick cat
run "document.querySelector('#toggle-rightbar').click()"
check "hidden, it still filters, and its button tells" "$filter.offsetWidth === 0 && $names === 'IMG_1.png' && document.querySelector('#toggle-rightbar').matches('.active')"
click_row sub
check "another folder starts unfiltered" "$count === '0 张图片' && !document.querySelector('#toggle-rightbar').matches('.active')"
click_row '图片 #1'
check "and so does this one again" "document.querySelectorAll('.tile').length === 4"
run "document.querySelector('#toggle-rightbar').click()"
pick cat

run "document.querySelector('.sidebar .manage-tags').click()"
check "it opens the dialog with every tag, in no group yet" "$manager.matches(':modal') && $managed === ':红,cat,Dog' && document.querySelector('.tag-group h3').textContent === '未分组' && document.activeElement.id === 'tag-search'"
check "which is round and flat as the settings" "$flat && getComputedStyle($manager).borderRadius === '12px'"
problem="document.querySelector('#tag-manager-error')"
run "document.querySelector('#create-group').click()"
type_in Animals
check "a group is made" "$managed === 'Animals: :红,cat,Dog'"
run "document.querySelector('#create-group').click()"
type_in ANIMALS
check "but not twice" "$problem.textContent === '已有分组“Animals”' && !$problem.hidden && !!document.querySelector('#tag-manager form')"
type_in Colors
check "the name is corrected" "$managed === 'Animals: Colors: :红,cat,Dog' && $problem.hidden"
check "the + says what it does" "document.querySelector('#create-tag').title === '新建 Tag'"
run "document.querySelector('#create-tag').click()"
check "it asks for the name" "document.activeElement === document.querySelector('#tag-manager-create input')"
check "a new tag has a random color, unless one is picked" "document.querySelector('.tag-colors :checked').parentElement.textContent === '随机' && document.querySelectorAll('.tag-colors input').length === 14"
shot tag-create
type_in '  big   bird ，fox' Animals
check "new tags are in their group, without images" "$managed === 'Animals:big bird,fox Colors: :红,cat,Dog' && [...document.querySelectorAll('.tag-chip')].find(c => c.dataset.tag === 'fox').querySelector('.count').textContent === '0'"
check "and not in the sidebar, which has those of images" "$in_sidebar === '红1,cat1,Dog1'"
run "document.querySelector('.tag-group[data-group=Colors] [title*=新建]').click()"
check "the + of a group is for that group" "document.querySelector('#tag-manager select').selectedOptions[0].text === 'Colors'"
type_in 'blue，FOX，green'
check "a tag there already is refused, the rest is left to correct" "$problem.textContent === '已有 Tag“fox”' && document.querySelector('#tag-manager form input').value === 'FOX, green' && $managed.includes('Colors:blue ')"
type_in green
check "and made then" "$managed === 'Animals:big bird,fox Colors:blue,green :红,cat,Dog'"
colors_of() { echo "[...document.querySelectorAll('$1')].filter(e => (e.dataset.tag ?? e.title ?? '') === '$2' || e.textContent === '$2').map(e => e.style.getPropertyValue('--tag')).join()"; }
edit cat
check "the color it has is selected" "document.querySelector('.tag-colors :checked').parentElement.style.getPropertyValue('--tag') === $(colors_of '#tag-manager .tag-chip' cat) && document.querySelectorAll('.tag-colors input').length === 13"
run "document.querySelector('.tag-colors input[value=\"#abdfff\"]').click()"
check "one picked shows at the tag, not elsewhere yet" "$(colors_of '#tag-manager .tag-chip' cat) === '#abdfff' && document.querySelector('.tag-colors :checked').parentElement.title === '天蓝'"
shot tag-color
type_in cat
check "saved, it shows everywhere" "$(colors_of '#tag-manager .tag-chip' cat) === '#abdfff' && $(colors_of '#tags .tag-chip' cat) === '#abdfff' && $(colors_of '.filter-tag .label' cat) === '#abdfff' && !document.querySelector('#tag-manager form')"
edit cat
check "the panel of any color is closed" "document.querySelector('.color-panel').offsetHeight === 0"
run "document.querySelector('.tag-colors input[value=custom]').click()"
fields="[...document.querySelectorAll('.color-fields input')].map(i => i.value).join()"
check "it opens at the color there was" "document.querySelector('.color-panel').offsetHeight > 0 && $fields === '171,223,255,#abdfff' && $flat"
run "const i = document.querySelector('.color-fields input'); i.value = '300'; i.dispatchEvent(new Event('input')); i.dispatchEvent(new Event('change'))"
check "red is typed, to 255 at most" "$fields === '255,223,255,#ffdfff'"
run "const r = document.querySelector('.color-square').getBoundingClientRect(); document.querySelector('.color-square').dispatchEvent(new PointerEvent('pointerdown', {bubbles: true, clientX: r.right, clientY: r.top}))"
check "a press in the square picks the shade" "$fields === '255,0,255,#ff00ff'"
run "const h = document.querySelector('.color-hue'); h.value = 240; h.dispatchEvent(new Event('input'))"
check "and the slider the hue" "$fields === '0,0,255,#0000ff' && $(colors_of '#tag-manager .tag-chip' cat) === '#0000ff'"
check "the text turns light on a dark color" "document.querySelector('#tag-manager .tag-chip[aria-expanded=true]').style.getPropertyValue('--tag-text') === '#ffffff'"
run "const i = document.querySelector('.color-hex'); i.value = '#1a7f5a'; i.dispatchEvent(new Event('input'))"
check "or it is typed in hex" "$fields === '26,127,90,#1a7f5a'"
shot tag-color-custom
type_in cat
check "any color is saved" "$(colors_of '#tags .tag-chip' cat) === '#1a7f5a' && $(colors_of '.filter-tag .label' cat) === '#1a7f5a'"
edit cat
check "and is there to go on from" "document.querySelector('.tag-colors :checked').value === 'custom' && $fields === '26,127,90,#1a7f5a'"
run "document.activeElement.dispatchEvent(new KeyboardEvent('keydown', {key: 'Escape', bubbles: true, cancelable: true}))"
edit cat
check "editing starts from the name and group" "document.activeElement.value === 'cat' && document.querySelector('#tag-manager select').selectedOptions[0].text === '未分组'"
shot tag-edit
type_in cat Animals
check "a tag goes in a group" "$managed === 'Animals:big bird,cat,fox Colors:blue,green :红,Dog' && $in_sidebar === '红1,cat1,Dog1'"
shot tag-manager
find_tag DO
check "the search finds tags in any case" "$managed === ':Dog'"
find_tag color
check "and groups, with all they have" "$managed === 'Colors:blue,green'"
find_tag x9
check "or says there are none" "document.querySelector('#tag-manager-list').textContent === '没有匹配的 Tag。'"
find_tag ''
edit cat
run "document.activeElement.dispatchEvent(new KeyboardEvent('keydown', {key: 'Escape', bubbles: true, cancelable: true}))"
check "escape leaves the editing, not the dialog" "$manager.open && !document.querySelector('#tag-manager form') && document.activeElement.dataset.tag === 'cat'"
edit cat
type_in ' '
check "an empty name is refused, and can be corrected" "$problem.textContent === '名称不能为空' && !$problem.hidden && !!document.querySelector('#tag-manager form')"
type_in kitten
check "a filter follows the new name" "$names === 'IMG_1.png' && $filters === '红1,Dog1,kitten1'"
check "a tag is renamed in its group, in the sidebar too" "$managed === 'Animals:big bird,fox,kitten Colors:blue,green :红,Dog' && $in_sidebar === '红1,Dog1,kitten1' && $problem.hidden"
edit kitten
type_in DOG
check "a name in use asks before merging" "document.querySelector('.question')?.textContent === '已有“Dog”。把“kitten”合并进去？此操作无法撤销。' && $in_sidebar === '红1,Dog1,kitten1'"
shot tag-merge
press 取消
check "nothing is merged when canceled" "!document.querySelector('.question') && $in_sidebar === '红1,Dog1,kitten1'"
edit kitten
type_in DOG
check "the question comes again" "!!document.querySelector('.question')"
press 合并
check "the two are merged, in the group there was" "$managed === 'Animals:big bird,Dog,fox Colors:blue,green :红' && $in_sidebar === '红1,Dog2'"
run "document.querySelector('.tag-group[data-group=Animals] [title=重命名分组]').click()"
type_in Beasts
check "a group is renamed" "$managed === 'Beasts:big bird,Dog,fox Colors:blue,green :红'"
run "document.querySelector('.tag-group[data-group=Beasts] [title=删除分组]').click()"
check "deleting a group asks, and says its tags stay" "document.querySelector('.question')?.textContent === '删除分组“Beasts”？其中的 3 个 Tag 会移到“未分组”，不会被删除。'"
shot group-delete
press 删除
check "they do" "$managed === 'Colors:blue,green :红,big bird,Dog,fox' && $in_sidebar === '红1,Dog2'"
run "document.querySelector('#close-tag-manager').click(); [...document.querySelectorAll('#tags .tag-chip')].find(r => r.title === '红').click()"
check "the dialog closes, and a tag shows" "!$manager.open && $heading === 'Tag：红'"
run "document.querySelector('.sidebar .manage-tags').click()"
edit 红
press 删除
check "deleting asks first" "document.querySelector('.question')?.textContent === '从 1 张图片上删除“红”？此操作无法撤销。' && $in_sidebar === '红1,Dog2'"
shot tag-delete
press 删除
check "a tag is deleted, and the list that showed it gives way to a folder" "$managed === 'Colors:blue,green :big bird,Dog,fox' && $in_sidebar === 'Dog2' && $heading === '图片 #1'"
run "[...document.querySelectorAll('#tags .tag-chip')].find(r => r.title === 'Dog').click()"
check "a tag shows behind the dialog" "$heading === 'Tag：Dog' && document.querySelectorAll('.tile').length === 2"
edit Dog
type_in cat Colors
check "a tag shown keeps showing under its new name" "$heading === 'Tag：cat' && document.querySelectorAll('.tile').length === 2 && $in_sidebar === 'cat2' && $managed === 'Colors:blue,cat,green :big bird,fox'"
run "$manager.dispatchEvent(new PointerEvent('pointerdown', {bubbles: true}))"
check "a press outside closes the dialog" "!$manager.open"
run "document.querySelector('#toggle-rightbar').click()"

# Several images at once. IMG_1.png and IMG_2.png have cat.
form="document.querySelector('.tagging-body')"
selected="[...document.querySelectorAll('.tile[aria-pressed=true]')].map(t => t.title).join()"
# click_tile <name> [event init]
click_tile() { run "const t = [...document.querySelectorAll('.tile')].find(t => t.title === '$1'); t.dispatchEvent(new MouseEvent('click', {bubbles: true, ${2:-}}))"; }
click_check() { run "[...document.querySelectorAll('.tile')].find(t => t.title === '$1').querySelector('.check').dispatchEvent(new MouseEvent('click', {bubbles: true}))"; }
key() { run "document.body.dispatchEvent(new KeyboardEvent('keydown', {key: '$1', bubbles: true, cancelable: true, ${2:-}}))"; }
# The tags to add: those picked above, the others below, by group.
picked="[...document.querySelectorAll('#tagging .picked .label')].map(l => l.textContent).join()"
choices="[...document.querySelectorAll('#tagging .choices section')].map(g => g.dataset.group + ':' + [...g.querySelectorAll('.label')].map(l => l.textContent).join()).join(' ')"
add="[...document.querySelectorAll('#tagging .tagging-row button')].find(b => b.textContent === '添加')"
click_row '图片 #1'
check "nothing is selected at first" "$selected === '' && $form.offsetHeight === 0"
click_check IMG_2.png
check "the mark on an image selects it" "$selected === 'IMG_2.png' && document.querySelector('.selected-count').textContent === '已选 1 张'"
check "a tag it has is not there to add" "$choices === 'Colors:blue,green :big bird,fox'"
check "which opens the sidebar, to tag above and filter below" "(() => { const [r, t, f] = ['#rightbar', '#tagging', '#filter'].map(q => document.querySelector(q).getBoundingClientRect()); return r.width === 260 && r.right === innerWidth && t.bottom === f.top && t.left >= r.left && $form.offsetHeight > 0 && $form.scrollWidth <= $form.clientWidth })() && $flat"
run "document.querySelector('#tagging .disclosure-toggle').click()"
check "what tags hides there too, the selection stays" "$form.offsetHeight === 0 && document.querySelector('#tagging .disclosure-toggle').ariaExpanded === 'false' && $selected === 'IMG_2.png' && $flat"
shot selection-collapsed
run "document.querySelector('#tagging .disclosure-toggle').click()"
check "and shows again" "$form.offsetHeight > 0"
run "document.querySelector('#toggle-rightbar').click()"
check "it can be closed" "$filter.offsetWidth === 0"
click_tile IMG_10.png
check "then a click selects too, and opens nothing" "$selected === 'IMG_2.png,IMG_10.png' && !document.querySelector('.stage')"
check "and leaves the sidebar closed" "$filter.offsetWidth === 0"
run "document.querySelector('#toggle-rightbar').click()"
click_tile broken.jpg 'shiftKey: true'
check "with shift, all up to there" "$selected === 'broken.jpg,IMG_1.png,IMG_2.png,IMG_10.png'"
click_tile IMG_1.png 'metaKey: true'
check "a click takes one off" "$selected === 'broken.jpg,IMG_2.png,IMG_10.png'"
# click_tag <tag>. drag_tag <tag> <box>: onto it, and drops it if it may be.
click_tag() { run "[...document.querySelectorAll('.tag-box .tag-chip')].find(c => c.title === '$1').click()"; }
drag_tag() { run "const c = [...document.querySelectorAll('.tag-box .tag-chip')].find(c => c.title === '$1'), to = document.querySelector('$2'), dataTransfer = new DataTransfer(), fire = (e, type) => e.dispatchEvent(new DragEvent(type, {bubbles: true, cancelable: true, dataTransfer})); fire(c, 'dragstart'); window.taken = !fire(to, 'dragover'); window.lit = to.matches('.over'); if (window.taken) fire(to, 'drop'); fire(c, 'dragend')"; }
check "the tags are below, also one that only some have, and none is picked" "$picked === '' && $choices === 'Colors:blue,cat,green :big bird,fox' && $add.disabled && !document.querySelector('.tagging input')"
check "those picked are above those to pick from" "document.querySelector('.picked').getBoundingClientRect().bottom < document.querySelector('.choices').getBoundingClientRect().top"
click_tag fox
check "a click picks a tag, and adds nothing yet" "$picked === 'fox' && $choices === 'Colors:blue,cat,green :big bird' && !$add.disabled && $in_sidebar === 'cat2'"
drag_tag blue .picked
check "so does dragging it up" "window.taken && window.lit && $picked === 'fox,blue' && $choices === 'Colors:cat,green :big bird' && !document.querySelector('.over')"
drag_tag blue .picked
check "dropped where it was, it stays" "!window.taken && !window.lit && $picked === 'fox,blue'"
shot selection-picked
drag_tag fox .choices
check "dragging it down puts it back in its group" "window.taken && $picked === 'blue' && $choices === 'Colors:cat,green :big bird,fox'"
click_tag blue
check "and so does a click" "$picked === '' && $choices === 'Colors:blue,cat,green :big bird,fox' && $add.disabled"
run "const c = [...document.querySelectorAll('.choices .tag-chip')].find(c => c.title === 'blue'); c.focus(); c.click()"
check "the keyboard goes on to the next tag" "$picked === 'blue' && document.activeElement.title === 'cat' && !!document.activeElement.closest('.choices')"
run "document.querySelector('.tagging .icon-button').click()"
check "the + opens the dialog to create a tag" "$manager.open && document.activeElement.matches('#tag-manager-create input')"
type_in draft Colors
check "which is then there to pick, those picked staying so" "$picked === 'blue' && $choices === 'Colors:cat,draft,green :big bird,fox'"
run "$manager.close()"
click_tag draft
run "document.querySelector('.sidebar .manage-tags').click()"
edit draft
type_in new ''
check "a tag picked stays so under a new name" "$picked === 'blue,new'"
run "$manager.close()"
check "a filled sidebar stays flat, and fits" "$flat && $form.scrollWidth <= $form.clientWidth"
run "$add.click()"
check "all of them are tagged, no other" "$in_sidebar === 'blue3,cat2,new3' && document.querySelector('.tagging .status').textContent === '已给 3 张图片添加 Tag。'"
check "they stay selected, for more, and the tags all have now are not offered" "$selected === 'broken.jpg,IMG_2.png,IMG_10.png' && $picked === '' && $choices === 'Colors:cat,green :big bird,fox' && $add.disabled"
shot selection
key Escape
check "escape selects none, and a hint takes the place" "$selected === '' && $form.offsetHeight === 0 && document.querySelector('.tagging .disclosure-body > p').offsetHeight > 0"
shot selection-none
key a 'metaKey: true'
check "command-A selects all" "document.querySelectorAll('.tile[aria-pressed=true]').length === 4"
pick cat
check "what a filter hides is no longer selected" "$selected === 'IMG_1.png,IMG_2.png' && document.querySelector('.selected-count').textContent === '已选 2 张'"
run "document.querySelector('#clear-filter').click(); document.querySelector('#toggle-rightbar').click()"
check "nor comes back" "$names.split(',').length === 4 && $selected === 'IMG_1.png,IMG_2.png'"
click_row empty
click_row '图片 #1'
check "another list starts with none" "document.querySelectorAll('.tile').length === 4 && $selected === '' && $form.offsetHeight === 0"
click_tile IMG_10.png
run "document.querySelector('.inspection footer button').click()"
check "view image opens the selected file with its new tags" "!!document.querySelector('.stage') && [...document.querySelectorAll('.chip .label')].map(l => l.textContent).join() === 'blue,new'"
click_row empty

# The images in the subfolders. 图片 #1 has 4 of its own.
nested="document.querySelector('.bar-actions .nested')"
check "a folder whose subfolders have no images offers none" "$heading === 'empty' && !$nested"
mkdir -p "$pics/empty/deep/deeper" && cp "$pics/IMG_1.png" "$pics/empty/deep/deeper/IMG_1.png" && echo more >>"$pics/empty/deep/deeper/IMG_1.png"
click_row empty
check "one without images of its own offers those deep inside" "$nested?.ariaChecked === 'false' && !document.querySelector('.tile')"
check "the switch precedes sorting" "$nested.nextElementSibling.matches('.sort-order')"
shot nested-offer
run "$nested.click()"
{ cat "$work/sample.png"; echo nested; } >"$pics/sub/a&b.png"
check "which then show" "$names === 'IMG_1.png' && document.querySelector('.tile').title === 'deep/deeper/IMG_1.png' && $nested.ariaChecked === 'true'"
click_row '图片 #1'
check "another folder starts with its own images" "$names === 'broken.jpg,IMG_1.png,IMG_2.png,IMG_10.png' && $nested?.ariaChecked === 'false' && $flat"
check "the switch is level with sorting" "(() => { const [n, e] = [$nested, document.querySelector('.sort-order')].map(b => b.getBoundingClientRect()); return n.width > 100 && n.right < e.left && n.top === e.top && n.height === e.height })()"
# As narrow as the window may be, with both sidebars.
run "document.querySelector('.app').style.width = '900px'; document.querySelector('#toggle-rightbar').click()"
check "with little room, the bar still holds all of it" "(() => { const b = document.querySelector('.content > .bar'), r = b.getBoundingClientRect(), t = b.querySelector('h1').getBoundingClientRect(), a = [...b.querySelectorAll('button:not([hidden])')].map(x => x.getBoundingClientRect()); return r.width === 436 && b.scrollWidth <= b.clientWidth && t.width >= 40 && a[0].height === a[1].height && $nested.offsetWidth < 40 && $nested.title === '加载子文件夹图片' && t.right <= a[0].left && a.every((x, i) => x.right <= r.right && Math.abs(x.top + x.bottom - a[0].top - a[0].bottom) < 2 && (!i || a[i - 1].right <= x.left)) })()"
shot nested-narrow
run "document.querySelector('.app').removeAttribute('style'); document.querySelector('#toggle-rightbar').click()"
run "$nested.click()"
all_names="broken.jpg,IMG_1.png,IMG_2.png,IMG_10.png,IMG_1.png,a&b.png"
check "all images of the subfolders show after its own" "$names === '$all_names' && document.querySelector('.content > .bar .muted').textContent === '6 张图片'"
check "the tree stays as it was" "document.querySelector('.row[aria-selected=true] .label').textContent === '图片 #1'"
shot nested
click_check sub/a\&b.png
check "they can be selected" "$selected === 'sub/a&b.png'"
click_tag green
run "$add.click()"
check "and tagged" "$in_sidebar.includes('green1')"
pick green
check "and filtered" "$names === 'a&b.png'"
run "document.querySelector('#clear-filter').click()"
check "until the filter is cleared" "$names === '$all_names'"
run "$nested.click()"
check "the button hides them, and none of them stays selected" "$names === 'broken.jpg,IMG_1.png,IMG_2.png,IMG_10.png' && $selected === '' && document.querySelector('.tagging-body').hidden"
run "$nested.click()"
check "and shows them again" "$names === '$all_names'"
click_tile sub/a\&b.png
run "document.querySelector('.inspection footer button').click()"
check "one opens as any other" "document.querySelector('#details').textContent.includes('/sub/a&b.png') && document.querySelector('.row[aria-selected=true] .label').textContent === '图片 #1'"
run "window.dispatchEvent(new Event('focus'))"
sleep 1
check "and stays open as the window comes back" "!!document.querySelector('.stage') && document.querySelector('#details').textContent.includes('/sub/a&b.png')"
run "document.querySelector('#back').click()"
check "back leads to all of them" "$names === '$all_names' && $nested.ariaChecked === 'true'"
rm -r "$pics/empty/deep" "$pics/sub/a&b.png"
click_row empty
check "without images any more, nothing is offered" "$heading === 'empty' && !$nested && $labels === '图片 #1,empty,sub'"
click_row '图片 #1'
check "and a folder left starts with its own again" "!$nested && document.querySelectorAll('.tile').length === 4"
check "the inspector closes when leaving a folder" "document.querySelector('#rightbar').hidden"
click_row empty

# The sidebar's own buttons.
check "the sidebar's buttons say what they do" \
  "['add-folder', 'hide-sidebar'].map(i => document.getElementById(i).title).join() === '添加文件夹,收起侧栏'"
check "they are at its top right, clear of the window's controls" \
  "(() => { const [a, b, s, t] = ['#add-folder', '#hide-sidebar', '.sidebar', '#tree'].map(q => document.querySelector(q).getBoundingClientRect()); return a.top >= b.bottom && a.bottom <= t.top && Math.abs(a.right-b.right) < 2 && s.right-b.right >= 14 })()"
# main.go puts the window's controls in the middle of the title bar.
level() { echo "(() => { const h = parseFloat(getComputedStyle(document.documentElement).getPropertyValue('--mygo-titlebar-height')) || 0; return [...document.querySelectorAll('$1')].every(e => { const r = e.getBoundingClientRect(); return h === 0 || Math.abs((r.top + r.bottom - h) / 2) <= 0.5 }) })()"; }
check "the collapse button is level with the window controls" "$(level '#hide-sidebar')"
run "document.querySelector('#hide-sidebar').click()"
check "the sidebar hides, and the content fills the window" \
  "document.querySelector('.sidebar').offsetWidth === 0 && document.querySelector('main').getBoundingClientRect().left === 0 && document.querySelector('main').getBoundingClientRect().right === innerWidth"
clear_of="(() => { const px = parseFloat(getComputedStyle(document.documentElement).getPropertyValue('--mygo-titlebar-inset-left')) || 0; const b = document.querySelector('#show-sidebar').getBoundingClientRect(), n = document.querySelector('#navigation').firstElementChild.getBoundingClientRect(); return b.left > px && b.right < n.left && Math.abs(b.top + b.bottom - n.top - n.bottom) < 4 })()"
check "the button to show it is between the window's controls and the title" "$clear_of"
check "and level with them" "$(level '#show-sidebar')"
shot no-sidebar
run "document.querySelector('#show-sidebar').click()"
check "the sidebar shows again" "document.querySelector('.sidebar').offsetWidth === 204 && document.querySelector('#show-sidebar').hidden"
run "document.querySelector('#add-folder').click()"
check "a folder is added from the sidebar" "$labels === '图片 #1,empty,sub,more'"
run "[...document.querySelectorAll('#folders .folder')].find(f => f.textContent.includes('more')).querySelector('button.secondary').click()"
check "and removed in the settings" "$labels === '图片 #1,empty,sub'"

settings="document.querySelector('#settings')"
check "the sidebar has the settings" "document.querySelector('#open-settings').textContent === '设置' && !$settings.open"
run "document.querySelector('#open-settings').click()"
check "the settings open over the panes" \
  "$settings.matches(':modal') && document.querySelector('#access').offsetHeight > 0 && document.querySelector('#content').offsetHeight > 0"
check "the settings fit in the window, below its controls" \
  "(() => { const r = $settings.getBoundingClientRect(); return r.top >= 44 && r.bottom <= innerHeight && r.left > 0 && r.right < innerWidth })()"
check "the settings have the categories at the left, the panel at the right" \
  "(() => { const [s, a, b] = ['#settings', '.categories', '.category-pane'].map(q => document.querySelector(q).getBoundingClientRect()); return a.left - s.left <= 1 && a.right === b.left && s.right - b.right <= 1 && a.height === b.height && [...document.querySelectorAll('.category')].map(c => c.textContent).join() === '访问授权,管理的文件夹,AI Provider,提示词' })()"
check "they open at the first category" \
  "document.querySelector('#category-title').textContent === '访问授权' && document.querySelector('#managed').offsetHeight === 0"
check "nothing else is round in the settings, nor casts a shadow" "$flat"
check "the settings are round, and so are the boxes in them" \
  "(s => s.borderRadius === '12px' && s.overflow === 'hidden')(getComputedStyle($settings)) && [...document.querySelectorAll('.panels :is(.error, .summary, .modes, .empty)')].every(e => getComputedStyle(e).borderRadius === '6px')"
check "errors show in the settings while they are open" "$settings.contains(document.querySelector('#error'))"
shot settings
size="$settings.offsetWidth + 'x' + $settings.offsetHeight"
run "window.sizeBefore = $size; document.querySelector('#tab-access').dispatchEvent(new KeyboardEvent('keydown', {key: 'ArrowDown', bubbles: true}))"
check "the down key goes to the next category" \
  "document.querySelector('#category-title').textContent === '管理的文件夹' && document.querySelector('#folders').offsetHeight > 0 && document.querySelector('#access').offsetHeight === 0 && document.activeElement.id === 'tab-managed'"
check "the settings keep their size" "$size === window.sizeBefore"
shot settings-managed
run "document.querySelector('#managed .add').click()"
check "a folder is added there" "document.querySelectorAll('#folders .folder').length === 2"
run "document.querySelectorAll('#folders .folder')[1].querySelector('button.secondary').click()"
check "and removed there" "document.querySelectorAll('#folders .folder').length === 1"
run "document.querySelector('#tab-access').click()"
check "a click goes back to the first category" "document.querySelector('#access').offsetHeight > 0 && document.querySelector('#managed').offsetHeight === 0"
# The AI providers, at a server of the test's own. e2e.go keeps the keys in memory.
bun -e 'const s = Bun.serve({ hostname: "127.0.0.1", port: 0, fetch: (r) => new URL(r.url).pathname !== "/v1/models" ? new Response("", { status: 404 }) : r.headers.get("authorization") === "Bearer sk-e2e" ? Response.json({ data: [{ id: "vision-b" }, { id: "vision-a" }] }) : new Response("", { status: 401 }) }); await Bun.write(process.argv[1], String(s.port))' "$work/port" &
provider=$!
for _ in $(seq 50); do [ -s "$work/port" ] && break; sleep 0.1; done
api="http://127.0.0.1:$(cat "$work/port")/v1"
ai="document.querySelector('#ai')"
told="document.querySelector('.ai-form .status')"
providers="[...document.querySelectorAll('.provider')].map(p => p.querySelector('strong').textContent + (p.querySelector('input').checked ? '*' : '')).join()"
# fill <field> <value>. ai_press <button> [provider]
fill() { run "const f = document.querySelector('.ai-form [name=$1]'); f.value = '$2'; f.dispatchEvent(new Event(f.tagName === 'SELECT' ? 'change' : 'input', {bubbles: true}))"; }
ai_press() { run "[...document.querySelectorAll('#ai button')].filter(b => !'${2:-}' || b.closest('.provider')?.textContent.includes('${2:-}')).find(b => b.textContent === '$1').click()"; }
model="document.querySelector('.ai-form [name=model]')"
chosen="[...document.querySelectorAll('.model-chip .label')].map(l => l.textContent).join()"
listed="[...document.querySelectorAll('.model-option')].map(o => o.textContent + (o.ariaSelected === 'true' ? '*' : '')).join()"
click_model() { run "[...document.querySelectorAll('.model-option')].find(o => o.dataset.model === '$1').click()"; }
press_key() { run "$model.dispatchEvent(new KeyboardEvent('keydown', {key: '$1', bubbles: true, cancelable: true}))"; }
run "document.querySelector('#tab-ai').click()"
check "the settings have the AI providers, none at first" "document.querySelector('#category-title').textContent === 'AI Provider' && $ai.offsetHeight > 0 && !!$ai.querySelector('.empty') && $flat"
purposes="[...document.querySelectorAll('#ai .purposes [role=tab]')].map(t => t.textContent + (t.ariaSelected === 'true' ? '*' : '')).join()"
check "a bar at the top tells what they are for" "$purposes === '图像反推*,图像编辑' && $ai.textContent.includes('用于图像反推') && document.querySelector('.purposes').getBoundingClientRect().bottom <= document.querySelector('.purpose').getBoundingClientRect().top"
shot ai-none
ai_press 添加服务商
check "adding one shows a form, with the usual address" "document.querySelector('.ai-form [name=baseURL]').value === 'https://api.openai.com/v1' && document.querySelector('.ai-form [name=key]').type === 'password' && document.activeElement.name === 'name' && $flat"
fill kind anthropic
check "which goes with the kind" "document.querySelector('.ai-form [name=baseURL]').value === 'https://api.anthropic.com/v1'"
fill baseURL "$api"
fill kind openai
check "but one typed stays" "document.querySelector('.ai-form [name=baseURL]').value === '$api'"
fill name Mine
fill key wrong
ai_press 测试连接
check "a wrong key is told, without a check mark" "$told.matches('.bad') && !$told.querySelector('.icon') && $told.textContent.includes('401')"
fill key sk-e2e
ai_press 测试连接
check "a test that connects shows a green check mark" "$told.textContent === '连接成功，可用模型 2 个。' && $told.matches('.ok') && !!$told.querySelector('.icon-check') && getComputedStyle($told.querySelector('.icon')).color === (() => { const p = document.createElement('i'); p.style.color = 'var(--ok)'; document.body.append(p); const c = getComputedStyle(p).color; p.remove(); return c })()"
shot ai-tested
check "the list of models is closed" "document.querySelector('.model-list').offsetHeight === 0 && $listed === 'vision-a,vision-b'"
run "document.querySelector('.model-toggle').click()"
check "and opens below the field" "document.querySelector('.model-list').getBoundingClientRect().top >= document.querySelector('.model-field').getBoundingClientRect().bottom && $model.ariaExpanded === 'true' && $flat"
click_model vision-b
click_model vision-a
check "several can be selected, and it stays open" "$chosen === 'vision-b,vision-a' && $listed === 'vision-a*,vision-b*' && document.querySelector('.model-list').offsetHeight > 0"
shot ai-models
click_model vision-b
check "and taken off again" "$chosen === 'vision-a' && $listed === 'vision-a*,vision-b'"
fill model B
check "typing filters the list" "$listed.startsWith('vision-b,') || $listed === 'vision-b,添加“B”'"
fill model own-model
check "one not listed can be added" "$listed === '添加“own-model”'"
press_key Enter
check "with return, which does not save yet" "$chosen === 'vision-a,own-model' && $model.value === '' && !!document.querySelector('.ai-form')"
press_key ArrowDown
press_key ArrowDown
check "the arrow keys go through the list" "document.querySelectorAll('.model-option.active').length === 1"
press_key Escape
check "escape closes the list, not the form" "document.querySelector('.model-list').offsetHeight === 0 && !!document.querySelector('.ai-form')"
press_key Backspace
check "backspace takes the last one off" "$chosen === 'vision-a'"
fill model vision-b
shot ai-form
run "document.querySelector('.ai-form').requestSubmit()"
check "it is saved, and in use, also with the model typed last" "$providers === 'Mine*' && document.querySelector('.provider').textContent.includes('vision-a, vision-b') && document.querySelector('.provider').textContent.includes('已保存 API Key')"
grep -q '"name": "Mine"' "$JINGHUA_DATA/ai.json" && ! grep -rq 'sk-e2e' "$JINGHUA_DATA" && echo "ok    its key is in no file" || { echo "FAIL  its key is in no file"; failed=1; }
run "document.querySelector('#ai-edit').click()"
check "those to edit images are others, none at first" "$purposes === '图像反推,图像编辑*' && $ai.textContent.includes('用于图像编辑') && !!$ai.querySelector('.empty') && $providers === '' && $flat"
shot ai-edit
ai_press 添加服务商
check "of the kinds that can" "[...document.querySelectorAll('.ai-form [name=kind] option')].map(o => o.value).join() === 'openai,gemini'"
fill name Painter
fill model painter-1
press_key Enter
run "document.querySelector('#ai-describe').click()"
check "the first ones are there still" "$purposes === '图像反推*,图像编辑' && $providers === 'Mine*'"
run "document.querySelector('#ai-describe').dispatchEvent(new KeyboardEvent('keydown', {key: 'ArrowRight', bubbles: true, cancelable: true}))"
check "what was being filled in is there on return" "$purposes === '图像反推,图像编辑*' && document.querySelector('.ai-form [name=name]').value === 'Painter' && $chosen === 'painter-1' && document.activeElement.id === 'ai-edit'"
run "document.querySelector('.ai-form').requestSubmit()"
check "one is saved there" "$providers === 'Painter*' && $ai.textContent.includes('painter-1')"
run "document.querySelector('#ai-describe').click()"
check "and only there" "$providers === 'Mine*'"
ai_press 添加服务商
fill baseURL nonsense
run "document.querySelector('.ai-form').requestSubmit()"
check "a bad address is refused, and stays to be corrected" "$ai.querySelector('.error')?.textContent.includes('接口地址无效') && document.querySelector('.ai-form [name=baseURL]').value === 'nonsense'"
fill baseURL http://localhost:11434/v1
fill name Local
run "document.querySelector('.ai-form').requestSubmit()"
check "another is added, the first staying in use" "$providers === 'Mine*,Local'"
shot ai
run "document.querySelectorAll('.provider input')[1].click()"
check "another can be used" "$providers === 'Mine,Local*'"
ai_press 编辑 Mine
check "an edit never shows the key" "document.querySelector('.ai-form [name=key]').value === '' && document.querySelector('.ai-form [name=key]').placeholder.includes('已保存') && $chosen === 'vision-a,vision-b'"
ai_press 测试连接
check "but can test with it" "$told.textContent.startsWith('连接成功')"
fill baseURL http://localhost:1/v1
check "the check mark goes as the address changes" "$told.textContent === '' && !$told.querySelector('.icon')"
ai_press 测试连接
check "though not at another server" "$told.textContent === '服务器已更换，请重新输入 API Key'"
run "document.querySelector('.ai-form [name=name]').dispatchEvent(new KeyboardEvent('keydown', {key: 'Escape', bubbles: true, cancelable: true}))"
check "escape leaves the form, not the settings" "$settings.open && $providers === 'Mine,Local*'"
ai_press 删除 Local
check "deleting asks first" "!!document.querySelector('.provider .question') && document.querySelectorAll('.provider').length === 2"
run "document.querySelector('.provider .danger').click()"
check "then the one left is in use" "$providers === 'Mine*'"

# The prompts.
prompts="document.querySelector('#prompts')"
prompt_list="[...document.querySelectorAll('.prompt')].map(p => p.querySelector('strong').textContent + (p.querySelector('input').checked ? '*' : '')).join()"
write() { run "const f = document.querySelector('.prompt-form [name=$1]'); f.value = '$2'; f.dispatchEvent(new Event('input', {bubbles: true}))"; }
prompt_press() { run "[...document.querySelectorAll('#prompts button')].filter(b => !'${2:-}' || b.closest('.prompt')?.textContent.includes('${2:-}')).find(b => b.textContent === '$1').click()"; }
prompt_tabs="[...document.querySelectorAll('#prompts [role=tab]')].map(t => t.textContent + (t.ariaSelected === 'true' ? '*' : '')).join()"
run "document.querySelector('#tab-prompts').click()"
check "the settings have the prompts, none at first" "document.querySelector('#category-title').textContent === '提示词' && $prompts.offsetHeight > 0 && $ai.offsetHeight === 0 && $prompt_tabs === '图像反推*,图像编辑' && !!$prompts.querySelector('.empty') && $flat"
prompt_press 新建提示词
write name 详细描述
prompt_press 保存
check "one without text is refused, the name staying" "$prompts.querySelector('.error')?.textContent === '提示词内容不能为空' && document.querySelector('.prompt-form [name=name]').value === '详细描述'"
write text '描述主体、\n背景和光线。'
shot prompt-form
check "the form is flat, the name of the text at its top" "$flat && (t => t.previousElementSibling.getBoundingClientRect().top - t.getBoundingClientRect().top < 10)(document.querySelector('.prompt-form textarea'))"
prompt_press 保存
check "one is saved, and in use" "$prompt_list === '详细描述*' && !$prompts.querySelector('.error') && document.querySelector('.prompt').textContent.includes('背景和光线。')"
prompt_press 新建提示词
write name 关键词
write text 只输出关键词
prompt_press 保存
check "another is added, the first staying in use" "$prompt_list === '详细描述*,关键词'"
run "document.querySelectorAll('.prompt input')[1].click()"
check "another can be used, too" "$prompt_list === '详细描述,关键词*'"
shot prompts
run "document.querySelector('#prompts-edit').click()"
check "those to edit images are apart" "$prompt_tabs === '图像反推,图像编辑*' && $prompt_list === '' && $prompts.textContent.includes('用于图像编辑')"
prompt_press 新建提示词
write name 去背景
run "document.querySelector('#prompts-describe').click()"
check "the first are there still" "$prompt_list === '详细描述,关键词*'"
run "document.querySelector('#prompts-edit').click()"
check "and what was being written, on return" "document.querySelector('.prompt-form [name=name]')?.value === '去背景'"
write text 去掉背景
prompt_press 保存
check "it is saved there" "$prompt_list === '去背景*'"
run "document.querySelector('#prompts-describe').click()"
prompt_press 编辑 详细描述
check "one is changed, its lines as they were" "document.querySelector('.prompt-form [name=text]').value === '描述主体、\n背景和光线。'"
write name 详述
prompt_press 保存
check "under its new name" "$prompt_list === '详述,关键词*'"
prompt_press 删除 关键词
check "deleting one asks first" "document.querySelector('.prompt .question')?.textContent === '删除提示词“关键词”？此操作无法撤销。'"
run "document.querySelector('.prompt .danger').click()"
check "then the other is in use" "$prompt_list === '详述*'"
grep -q '去掉背景' "$JINGHUA_DATA/prompts.json" && echo "ok    the prompts are in their file" || { echo "FAIL  the prompts are in their file"; failed=1; }
run "document.querySelector('#tab-access').click()"
run "document.querySelector('#settings-title').dispatchEvent(new PointerEvent('pointerdown', {bubbles: true}))"
check "a press inside keeps the settings open" "$settings.open"
run "$settings.dispatchEvent(new PointerEvent('pointerdown', {bubbles: true}))"
check "a press outside closes the settings" "!$settings.open && !!document.querySelector('main > #error')"
run "document.querySelector('#open-settings').click()"
# As MyGo tells the page of another language.
lang() { run "__mygo.receive({t: 'event', n: 'mygo:locale', p: {locale: '$1', dir: 'ltr'}})"; }
lang en
check "the page changes to English as the language does" \
  "document.documentElement.lang === 'en' && document.querySelector('#open-settings').textContent === 'Settings' && document.querySelector('.folder .status').textContent.includes('Read and write · 4 images')"
check "the title of the category does too" "document.querySelector('#category-title').textContent === 'Access'"
check "nothing in the settings stays Chinese" \
  "!/\\p{Script=Han}/u.test([...document.querySelectorAll('#settings [data-t], #tag-manager [data-t], .manage-tags, #rightbar :is(h1, h2, h3, h4, .icon-button, button, .tagging .disclosure-body > p), #tag-manager .tag-group h3, #tag-manager button, .icon-button, #access .badge, #access .status, #access button, #summary, #ai :is(p, button), #prompts :is(p, .purposes button, #add-prompt)')].map(e => e.textContent + e.title).join())"
shot settings-en
run "document.querySelector('#close-settings').click()"
check "the button closes the settings" "!$settings.open"
open_image '图片 #1' IMG_1.png
check "nor in an image's details" "!/\\p{Script=Han}/u.test([...document.querySelectorAll('.details dt, .details h1, .details h2, .details button, #back')].map(e => e.textContent + (e.closest('.chip') ? '' : e.title)).join())"
shot image-en
lang zh-Hans
check "and back to Chinese" "document.querySelector('.details h1').textContent === '图片详情' && document.querySelectorAll('.chip').length === 1"

# The versions of an image, in a folder of their own.
{ cat "$work/sample.png"; echo versions; } >"$pics/sub/v.png"
before=$(shasum <"$pics/sub/v.png")
versions="[...document.querySelectorAll('.version')].map(v => v.querySelector('.label').textContent + (v.querySelector('.version-open').ariaCurrent === 'true' ? '*' : '') + (v.querySelector('.secondary') ? '' : '!')).join()"
canvas="document.querySelector('.stage canvas')"
tool() { run "[...document.querySelectorAll('.edit-tools button')].find(b => b.title === '$1' || b.textContent === '$1').click()"; }
# drag_crop <from x> <from y> <to x> <to y>, in fractions of the image.
drag_crop() { run "const c = $canvas, r = c.getBoundingClientRect(), fire = (type, x, y) => c.dispatchEvent(new PointerEvent(type, {bubbles: true, pointerId: 1, button: 0, clientX: r.left + x * r.width, clientY: r.top + y * r.height})); fire('pointerdown', $1, $2); fire('pointermove', $3, $4); fire('pointerup', $3, $4)"; }
click_row empty
open_image sub v.png
check "an image never edited has no versions" "document.querySelector('.version-list').hidden && !!document.querySelector('#edit-image')"
run "document.querySelector('#details .disclosure-toggle').ariaExpanded === 'true' || document.querySelector('#details .disclosure-toggle').click()"
create_tags vertag
pick_own vertag
add_own
check "it has a tag" "$own === 'vertag'"
run "document.querySelector('#edit-image').click()"
check "editing shows the image, with nothing to save yet" "$canvas?.width === 1024 && document.querySelector('#save-edit').disabled && document.querySelector('.edit-size').textContent === '1024 × 1024' && $flat"
shot edit
drag_crop 0.25 0.2 0.75 0.95
check "a drag crops it" "document.querySelector('.edit-size').textContent.startsWith('512 × 7') && !document.querySelector('#save-edit').disabled"
tool 向右旋转
check "it is turned, the crop too" "/^7\d\d × 512$/.test(document.querySelector('.edit-size').textContent)"
shot edit-crop
tool 重置
check "and as it was again" "document.querySelector('.edit-size').textContent === '1024 × 1024' && document.querySelector('#save-edit').disabled"
run "document.querySelector('#cancel-edit').click()"
check "canceling leaves the image" "document.querySelector('.stage img').naturalWidth === 1024 && !$canvas"
[ "$(ls "$pics/sub")" = v.png ] && echo "ok    and makes no file" || { echo "FAIL  and makes no file"; failed=1; }
run "document.querySelector('#edit-image').click()"
check "it can be edited again" "$canvas?.width === 1024"
drag_crop 0.25 0.02 0.75 0.98
tool 向左旋转
run "document.querySelector('#save-edit').click()"
check "saved, the new version shows, with its size" "document.querySelector('.content h1').textContent === 'v_v1.png' && document.querySelector('.stage img').naturalHeight === 512"
check "it is the current one, and tells what it was made of" "$versions === '原图,版本 1*!' && document.querySelectorAll('.version .muted')[0].textContent === '裁剪、旋转 · 基于原图'"
check "it has the tags of the original" "$own === 'vertag' && [...document.querySelectorAll('#tags .tag-chip')].find(t => t.title === 'vertag').textContent === 'vertag1'"
check "the versions are flat, and fit" "$flat && $round && document.querySelector('#details').scrollWidth <= document.querySelector('#details').clientWidth"
shot versions
[ "$(shasum <"$pics/sub/v.png")" = "$before" ] && [ -s "$pics/sub/v_v1.png" ] && echo "ok    the original is as it was, next to the new file" || { echo "FAIL  the original is as it was, next to the new file"; failed=1; }
run "document.querySelector('.chip button').click()"
check "a tag taken off it" "$own === ''"
run "document.querySelectorAll('.version-open')[0].click()"
check "stays on the original" "$own === 'vertag' && document.querySelector('.content h1').textContent === 'v.png' && $versions === '原图*,版本 1!'"
touch "$pics/sub"
{ cat "$work/sample.png"; echo other; } >"$pics/sub/other.png"
run "window.dispatchEvent(new Event('focus'))"
sleep 1
check "one not current stays open as the window comes back" "document.querySelector('.content h1').textContent === 'v.png' && $versions === '原图*,版本 1!'"
run "document.querySelector('#back').click()"
check "a list has the current one only, with the number of versions" "$names === 'other.png,v_v1.png' && [...document.querySelectorAll('.tile .versions')].map(v => v.textContent).join() === '2'"
shot versions-list
click_tile v_v1.png
check "the inspector lists both versions with the current one selected" "document.querySelector('.inspect-versions select').options.length === 2 && document.querySelector('.inspect-versions select').value.endsWith('/v_v1.png')"
run "document.querySelector('.inspection footer button').click()"
check "it opens the current one" "$versions === '原图,版本 1*!'"
run "document.querySelector('.version .secondary').click()"
check "another can be made the current" "$versions === '原图!,版本 1*' && [...document.querySelectorAll('#tags .tag-chip')].some(t => t.title === 'vertag')"
run "document.querySelector('#back').click()"
check "which the list has then" "$names === 'other.png,v.png'"
[ -s "$pics/sub/v_v1.png" ] && echo "ok    going back deletes nothing" || { echo "FAIL  going back deletes nothing"; failed=1; }
rm "$pics/sub/"*.png

# ComfyUI workflow metadata embedded in a PNG.
bun -e '
  const base = new Uint8Array(await Bun.file("resources/icon.png").arrayBuffer());
  const crcTable = new Uint32Array(256);
  for (let i = 0; i < 256; i++) {
    let c = i;
    for (let k = 0; k < 8; k++) c = (c & 1) ? (0xedb88320 ^ (c >>> 1)) : (c >>> 1);
    crcTable[i] = c >>> 0;
  }
  const chunk = (type, payload) => {
    const t = new TextEncoder().encode(type);
    const out = new Uint8Array(12 + payload.length);
    const dv = new DataView(out.buffer);
    dv.setUint32(0, payload.length);
    out.set(t, 4);
    out.set(payload, 8);
    let c = 0xffffffff;
    for (const b of t) c = crcTable[(c ^ b) & 0xff] ^ (c >>> 8);
    for (const b of payload) c = crcTable[(c ^ b) & 0xff] ^ (c >>> 8);
    dv.setUint32(8 + payload.length, (c ^ 0xffffffff) >>> 0);
    return out;
  };
  const textChunk = (k, v) => chunk("tEXt", new TextEncoder().encode(k + "\0" + v));
  const prompt = JSON.stringify({
    "3": { class_type: "KSampler", inputs: { seed: 123456, steps: 20, cfg: 7, sampler_name: "euler", scheduler: "normal", denoise: 1, positive: ["6", 0], negative: ["7", 0] } },
    "4": { class_type: "CheckpointLoaderSimple", inputs: { ckpt_name: "sdxl_demo.safetensors" } },
    "6": { class_type: "CLIPTextEncode", inputs: { text: "golden hour alpine lake" } },
    "7": { class_type: "CLIPTextEncode", inputs: { text: "lowres, blurry" } },
  });
  const workflow = JSON.stringify({ last_node_id: 7, version: 0.4, nodes: [{ id: 3 }, { id: 4 }, { id: 6 }, { id: 7 }], links: [] });
  const end = base.length - 12;
  const c1 = textChunk("prompt", prompt);
  const c2 = textChunk("workflow", workflow);
  const out = new Uint8Array(base.length + c1.length + c2.length);
  out.set(base.subarray(0, end), 0);
  out.set(c1, end);
  out.set(c2, end + c1.length);
  out.set(base.subarray(end), end + c1.length + c2.length);
  await Bun.write(process.argv[1], out);
' "$pics/sub/comfy.png"
click_row empty
open_image sub comfy.png
check "a ComfyUI image shows its workflow details" "!document.querySelector('.comfyui-panel').hidden && document.querySelector('.comfyui-panel').textContent.includes('4 个节点') && document.querySelector('.comfyui-panel').textContent.includes('golden hour alpine lake') && document.querySelector('.comfyui-panel').textContent.includes('sdxl_demo.safetensors') && document.querySelector('.comfyui-panel').textContent.includes('euler') && $flat && $round"
run "document.querySelector('#copy-comfyui').click()"
check "workflow JSON can be copied" "document.querySelector('.comfyui-panel .status').textContent === '已复制。'"
grep -q '"last_node_id": 7' "$JINGHUA_DATA/clipboard.txt" && echo "ok    copied JSON is written to clipboard" || { echo "FAIL  copied JSON is written to clipboard"; failed=1; }
run "document.querySelector('#export-comfyui').click()"
check "workflow JSON can be exported" "document.querySelector('.comfyui-panel .status').textContent === '已导出 exported-workflow.json。'"
grep -q '"last_node_id": 7' "$JINGHUA_SAVE" && echo "ok    exported JSON file has the workflow" || { echo "FAIL  exported JSON file has the workflow"; failed=1; }
run "document.querySelector('#view-comfyui').click()"
check "the workflow dialog opens with tabs and JSON" "document.querySelector('#comfyui-dialog').matches(':modal') && document.querySelector('.comfyui-json').textContent.includes('last_node_id') && $flat"
run "document.querySelector('#comfyui-tab-prompt').click()"
check "it switches to the API prompt JSON" "document.querySelector('.comfyui-json').textContent.includes('KSampler')"
run "document.querySelector('#close-comfyui').click()"
check "the workflow dialog closes" "!document.querySelector('#comfyui-dialog').open"
rm "$pics/sub/comfy.png"

# Mixed aspect ratios and equal column widths with a staggered second row.
for spec in 1:768 2:1024 3:1024 4:512 5:768 6:512 7:512 8:512; do
  sips -c "${spec#*:}" 768 "$work/sample.png" --out "$pics/sub/${spec%:*}.png" >/dev/null || exit 1
done
click_row sub
mixed="(() => {
  const images = [...document.querySelectorAll('.tile img')];
  if (images.length !== 8 || images.some(i => !i.naturalWidth)) return false;
  const r = images.map(i => i.getBoundingClientRect());
  return r.every((b,i) => Math.abs(b.height - b.width * images[i].naturalHeight / images[i].naturalWidth) <= 1 && b.width === r[0].width)
    && r[4].left === r[3].left && r[5].left === r[0].left && r[4].top < r[5].top
    && r[4].top - r[3].bottom === r[5].top - r[0].bottom && r[4].top > r[3].bottom;
})()"
check "mixed thumbnails keep their aspect ratios and fill the shortest column first" "$mixed"
shot masonry
run "document.querySelector('.tile').click()"
check "the inspector reflows the mixed grid to three columns" "(() => { const r = [...document.querySelectorAll('.tile img')].map(i => i.getBoundingClientRect()); return r[0].width === 220 && r[3].left === r[0].left && r[3].top > r[0].bottom })()"
run "document.querySelector('.inspection .bar button').click()"
check "closing the inspector restores the four aligned columns" "$mixed"
run "document.querySelector('.tile').dispatchEvent(new MouseEvent('dblclick'))"
check "a masonry tile still opens in the viewer" "!!document.querySelector('.stage img')"
run "document.querySelector('#back').click()"
check "returning from the viewer restores masonry" "$mixed"
run "document.querySelector('.app').style.height='480px'; const last=document.querySelector('.tile:last-child'); last.scrollIntoView({block:'end'}); last.click()"
check "a selected photo near the bottom stays visible after reflow" "(() => { const tile = document.querySelector('.tile:last-child'), rect = tile.getBoundingClientRect(), viewport = document.querySelector('.content').getBoundingClientRect(); return tile.ariaPressed === 'true' && tile.querySelector('img').width === 220 && rect.bottom <= viewport.bottom + 1 && rect.top >= viewport.top })()"
run "document.querySelector('.app').removeAttribute('style'); document.querySelector('.inspection .bar button').click()"
click_row '图片 #1'

check "nor are their thumbnails served" \
  "(await fetch('local-image://localhost/thumbnail?path=' + encodeURIComponent('$PWD/resources/icon.png'))).status === 403"
check "nor the icons of other folders" \
  "(await fetch('local-image://localhost/icon?path=' + encodeURIComponent('$PWD/resources'))).status === 403"
check "files outside the granted folders are refused" \
  "(await fetch('local-image://localhost/?path=' + encodeURIComponent('$PWD/resources/icon.png'))).status === 403"

run "document.querySelector('#open-settings').click()"
run "document.querySelector('#folders button.secondary').click()"
check "removing the last folder leaves the settings open" "$settings.open && !document.querySelector('.row') && !document.querySelector('#empty').hidden"
run "setTimeout(() => location.reload())"
sleep 1
check "without folders, the app starts with the settings" "$settings.open && !document.querySelector('.row')"
shot settings-first
run "document.querySelector('#tab-managed').click()"
shot settings-managed-first
run "document.querySelector('#close-settings').click()"
check "and the content leads to them" "document.querySelector('#content').textContent.includes('设置')"

[ $failed = 0 ] || { echo "--- log"; tail -20 "$work/log"; }
exit $failed
