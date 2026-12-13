#!/usr/bin/env bash

gallery_fragment_version=16

gallery_album_is_visible() {
  local album_rel=$1 allowed
  ((${#gallery_allowed_albums[@]} == 0)) && return 0
  for allowed in "${gallery_allowed_albums[@]}"; do
    [[ "$allowed" == "$album_rel" || "$allowed" == "$album_rel/"* || "$album_rel" == "$allowed/"* ]] && return 0
  done
  return 1
}

gallery_album_content_is_allowed() {
  local album_rel=$1 allowed
  ((${#gallery_allowed_albums[@]} == 0)) && return 0
  for allowed in "${gallery_allowed_albums[@]}"; do
    [[ "$allowed" == "$album_rel" || "$album_rel" == "$allowed/"* ]] && return 0
  done
  return 1
}

gallery_nested_album_preview_url() {
  local album_path=$1 album_name=$2 thumbs_dir=$3
  local preview_child preview_child_name preview_source preview_relative child_preview

  if gallery_album_content_is_allowed "$album_name"; then
    while IFS= read -r -d '' preview_source; do
      preview_relative=${preview_source#"$album_path"}; preview_relative=${preview_relative#/}
      gallery_thumbnail_url "$thumbs_dir/$album_name/$preview_relative.webp" \
        "$album_name/$preview_relative.webp"
      return
    done < <(gallery_find_album_cover "$album_path")
    while IFS= read -r -d '' preview_source; do
      preview_relative=${preview_source#"$album_path"}; preview_relative=${preview_relative#/}
      gallery_thumbnail_url "$thumbs_dir/$album_name/$preview_relative.webp" \
        "$album_name/$preview_relative.webp"
      return
    done < <(gallery_find_first_media "$album_path")
  fi

  while IFS= read -r -d '' preview_child; do
    preview_child_name=${preview_child%/}; preview_child_name=${preview_child_name##*/}
    gallery_album_is_visible "$album_name/$preview_child_name" || continue
    child_preview=$(gallery_nested_album_preview_url "$preview_child" "$album_name/$preview_child_name" "$thumbs_dir")
    if [[ -n "$child_preview" ]]; then
      printf '%s' "$child_preview"
      return
    fi
  done < <(gallery_find_child_albums "$album_path")
}

gallery_append_album_list_item() {
  local item=$1
  [[ -n "$album_list" ]] && album_list+=,
  album_list+="$item"
}

gallery_write_index() {
  local output_dir=$1 index_template=$2
  local index_path index_tmp rendered_index index_prefix index_suffix

  index_path="$output_dir/index.html"
  index_tmp=$(mktemp "$output_dir/.index-XXXXXX")
  # Do not use Bash's ${value//pattern/replacement} here: ampersands in the
  # replacement are interpreted specially and can reinsert the marker.
  index_prefix=${index_template%%__ALBUM_LIST__*}
  index_suffix=${index_template#*__ALBUM_LIST__}
  rendered_index=$index_prefix$album_list$index_suffix
  printf '%s' "$rendered_index" >"$index_tmp"
  mv -f -- "$index_tmp" "$index_path"
}

gallery_album_manifest_checksum() {
  local album_name=$1 metadata_dir=$2 manifest

  manifest="$metadata_dir/$album_name/md5sums.txt"

  [[ -f "$manifest" ]] || return 1
  cksum -- "$manifest" | awk '{print $1 ":" $2}'
}

# One pass over the visible immediate child albums of ALBUM_DIR. Fills the
# parallel arrays gallery_child_names/_paths/_albums/_photos (album and photo
# counts shown on the child's tile) and, when THUMBS_DIR is given,
# gallery_child_previews. The signature, the fragment's child records and the
# index entry all read these arrays so they cannot drift apart and the
# directory is scanned once per album.
# Usage: gallery_collect_children ALBUM_DIR ALBUM_REL [THUMBS_DIR]
gallery_collect_children() {
  local album_dir=$1 album_rel=$2 thumbs_dir=${3:-} child child_name tally preview
  gallery_child_names=() gallery_child_paths=() gallery_child_albums=()
  gallery_child_photos=() gallery_child_previews=()
  while IFS= read -r -d '' child; do
    child_name=${child%/}; child_name=${child_name##*/}
    gallery_album_is_visible "$album_rel/$child_name" || continue
    gallery_child_names+=("$child_name")
    gallery_child_paths+=("$child")
    gallery_count_child_albums_to tally "$child" "$album_rel/$child_name"
    gallery_child_albums+=("$tally")
    gallery_count_media_to tally "$child" "$album_rel/$child_name"
    gallery_child_photos+=("$tally")
    if [[ -n "$thumbs_dir" ]]; then
      preview=$(gallery_nested_album_preview_url "$child" "$album_rel/$child_name" "$thumbs_dir")
      gallery_child_previews+=("$preview")
    fi
  done < <(gallery_find_child_albums "$album_dir")
}

# Checksum of the collected children: names plus the album and photo counts
# shown on their tiles. A fragment embeds its child records, so adding,
# removing, renaming, or filling a child must invalidate it even when the
# album's own md5sums.txt manifest is unchanged.
gallery_children_signature() {
  local i names=''
  for i in "${!gallery_child_names[@]}"; do
    names+="${gallery_child_names[i]}:${gallery_child_albums[i]}:${gallery_child_photos[i]}"$'\n'
  done
  printf '%s' "$names" | cksum | awk '{print $1 ":" $2}'
}

gallery_album_needs_regeneration() {
  local album_path=$1 album_name=$2 thumbs_dir=$3 metadata_dir=$4 fragment_path=${5:-}

  if [[ -n "$fragment_path" ]]; then
    [[ -f "$fragment_path" ]] || return 0
    local manifest_checksum
    manifest_checksum=$(gallery_album_manifest_checksum "$album_name" "$metadata_dir") || return 0
    grep -qF -- "<!-- photina-media-manifest: $manifest_checksum -->" "$fragment_path" || return 0
    gallery_collect_children "$album_path" "$album_name"
    grep -qF -- "<!-- photina-children: $(gallery_children_signature) -->" "$fragment_path" || return 0
  fi

  return 1
}

gallery_cleanup_stale_fragments() {
  local albums_dir=$1 fragment_dir=$2 fragment fragment_rel album_rel

  [[ -d "$fragment_dir" ]] || return 0
  printf 'Checking for stale gallery fragments in %s ...\n' "$fragment_dir"
  while IFS= read -r -d '' fragment; do
    fragment_rel=${fragment#"$fragment_dir"/}
    album_rel=${fragment_rel%.html}
    [[ -d "$albums_dir/$album_rel" ]] && continue
    printf '\tRemoving stale gallery fragment: %s (no such original album)\n' "$fragment_rel"
    rm -f -- "$fragment"
  done < <(find -P "$fragment_dir" -type f -name '*.html' -print0)
  find -P "$fragment_dir" -mindepth 1 -depth -type d -empty -print -delete
}

# JSON list body (without brackets) of every visible descendant album path of
# ALBUM_DIR, relative to it ("Мая/07. 2 години"), for the page's search. The
# visibility check keeps names hidden from guests out of the guest index.
# Usage: gallery_descendant_paths_json ALBUM_DIR ALBUM_REL
gallery_descendant_paths_json() {
  local base=${1%/} album_rel=$2 path rel escaped out=''
  while IFS= read -r -d '' path; do
    rel=${path#"$base"/}
    gallery_album_is_visible "$album_rel/$rel" || continue
    gallery_js_escape_to escaped "$rel"
    out+="${out:+,}\"$escaped\""
  done < <(find -P "$base" -mindepth 1 -type d -print0 | LC_ALL=C sort -z)
  printf '%s' "$out"
}

gallery_generate_parent_album() {
  local album_path=$1 album_name=$2 thumbs_dir=$3 metadata_dir=$4 output_dir=$5 fragment_dir=$6 index_template=$7
  local i child_urls='' preview_url

  printf 'Generating album fragment: %s ...\n' "$album_name"
  preview_url=$(gallery_nested_album_preview_url "$album_path" "$album_name" "$thumbs_dir")
  gallery_collect_children "$album_path" "$album_name" "$thumbs_dir"
  for i in "${!gallery_child_names[@]}"; do
    [[ -n "$child_urls" ]] && child_urls+=,
    child_urls+=$(printf '{"title":"%s","thumbnail":"%s","albums":%s,"photos":%s,"url":"%s/albums/%s/%s.html"}' \
      "$(gallery_js_escape "${gallery_child_names[i]}")" "$(gallery_js_escape "${gallery_child_previews[i]}")" \
      "${gallery_child_albums[i]}" "${gallery_child_photos[i]}" \
      "$gallery_output_url_prefix" \
      "$(gallery_js_escape "$(gallery_url_escape_path "$album_name")")" \
      "$(gallery_js_escape "$(gallery_url_escape_path "${gallery_child_names[i]}")")")
  done
  gallery_append_album_list_item "$(printf '{"title":"%s","thumbnail":"%s","albums":%s,"photos":0,"children":[%s],"paths":[%s]}' \
    "$(gallery_js_escape "$album_name")" "$(gallery_js_escape "$preview_url")" \
    "${#gallery_child_names[@]}" "$child_urls" "$(gallery_descendant_paths_json "$album_path" "$album_name")")"
  gallery_write_index "$output_dir" "$index_template"
  gallery_write_nested_fragments "$album_path" "$album_name" "$thumbs_dir" "$metadata_dir" "$output_dir" "$fragment_dir"
}

gallery_generate_leaf_album() {
  local album_path=$1 album_name=$2 thumbs_dir=$3 metadata_dir=$4 output_dir=$5 fragment_dir=$6 index_template=$7
  local fragment_rel fragment_path fragment_tmp preview_url photos

  printf 'Generating album fragment: %s ...\n' "$album_name"
  fragment_rel="$album_name.html"
  fragment_path="$fragment_dir/$fragment_rel"
  if [[ -f "$fragment_path" ]] &&
    grep -qF -- "<!-- photina-fragment-version: $gallery_fragment_version -->" "$fragment_path" &&
    ! gallery_album_needs_regeneration "$album_path" "$album_name" "$thumbs_dir" "$metadata_dir" "$fragment_path"; then
    :
  else
    fragment_tmp=$(mktemp "$fragment_dir/.fragment-XXXXXX")
    gallery_render_album "$album_path" "$album_name" "$thumbs_dir" "$metadata_dir" "$output_dir" \
      "$thumbnail_size" "$thumbnail_display_mode" 3>&1 >"$fragment_tmp"
    mv -f -- "$fragment_tmp" "$fragment_path"
  fi
  preview_url=$(gallery_nested_album_preview_url "$album_path" "$album_name" "$thumbs_dir")
  gallery_collect_children "$album_path" "$album_name"
  gallery_count_media_to photos "$album_path" "$album_name"
  gallery_append_album_list_item "$(printf '{"title":"%s","thumbnail":"%s","albums":%s,"photos":%s,"url":"%s/albums/%s","paths":[%s]}' \
    "$(gallery_js_escape "$album_name")" "$(gallery_js_escape "$preview_url")" \
    "${#gallery_child_names[@]}" "$photos" \
    "$gallery_output_url_prefix" "$(gallery_url_escape_path "$fragment_rel")" \
    "$(gallery_descendant_paths_json "$album_path" "$album_name")")"
  gallery_write_index "$output_dir" "$index_template"
  gallery_write_nested_fragments "$album_path" "$album_name" "$thumbs_dir" "$metadata_dir" "$output_dir" "$fragment_dir"
}

generate_gallery() {
  local script_dir=$1 albums_dir=$2 output_dir=$3 thumbs_dir=$4 metadata_dir=$5 thumbnail_size=$6 thumbnail_display_mode=$7
  shift 7
  local -a allowed_albums=("$@")
  local index_template fragment_dir album_path album_name
  local -a direct_media=()
  gallery_allowed_albums=("${allowed_albums[@]}")
  gallery_output_url_prefix="/${output_dir##*/}"
  # shellcheck disable=SC2034 # read by gallery_print_template in core.sh
  gallery_template_dir="$script_dir/templates/gallery"

  echo "Generating gallery in $output_dir"
  mkdir -p -- "$output_dir/assets"
  cp -- "$script_dir/assets/favicon.png" "$output_dir/assets/favicon.png"
  cp -r -- "$script_dir/assets/fonts" "$output_dir/assets/"
  fragment_dir="$output_dir/albums"
  mkdir -p -- "$fragment_dir"
  gallery_cleanup_stale_fragments "$albums_dir" "$fragment_dir"
  album_list=
  index_template=$(<"$script_dir/templates/index.html.template")
  index_template=${index_template//__THUMBNAIL_SIZE__/$thumbnail_size}
  [[ "$index_template" == *'__ALBUM_LIST__'* ]] || die 'gallery template is missing __ALBUM_LIST__'
  printf '%s\n' 'Writing gallery index skeleton'
  gallery_write_index "$output_dir" "$index_template"
  while IFS= read -r -d '' album_path; do
    album_name=${album_path%/}; album_name=${album_name##*/}
    gallery_album_is_visible "$album_name" || continue
    direct_media=()
    if gallery_album_content_is_allowed "$album_name"; then
      while IFS= read -r -d '' source; do direct_media+=("$source"); done < <(gallery_find_media "$album_path")
    fi
    if ((${#direct_media[@]} == 0)); then
      gallery_generate_parent_album "$album_path" "$album_name" "$thumbs_dir" "$metadata_dir" "$output_dir" "$fragment_dir" "$index_template"
    else
      gallery_generate_leaf_album "$album_path" "$album_name" "$thumbs_dir" "$metadata_dir" "$output_dir" "$fragment_dir" "$index_template"
    fi
    gallery_write_index "$output_dir" "$index_template"
  done < <(gallery_find_child_albums "$albums_dir")
  echo 'Gallery generation complete'
  printf 'Gallery written to %s\n' "$output_dir/index.html"
}
