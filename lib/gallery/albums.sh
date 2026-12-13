#!/usr/bin/env bash

# Globals below are owned by generator.sh/media.sh/core.sh.
# shellcheck disable=SC2154,SC2034

gallery_render_album() {
  local album_dir=$1 album_rel=$2 thumbs_dir=$3 metadata_dir=$4 output_dir=$5 thumbnail_size=$6 thumbnail_display_mode=$7
  local source child child_name gallery_id item_index thumbnail_width thumbnail_height
  local child_preview_url child_url child_albums child_photos manifest_checksum
  local -a sources=()

  printf '<!-- photina-fragment-version: %s -->\n' "$gallery_fragment_version"
  if manifest_checksum=$(gallery_album_manifest_checksum "$album_rel" "$metadata_dir"); then
    printf '<!-- photina-media-manifest: %s -->\n' "$manifest_checksum"
  else
    printf '<!-- photina-media-manifest: missing -->\n'
  fi
  printf '<!-- photina-children: %s -->\n' "$(gallery_children_signature "$album_dir" "$album_rel")"

  # NanoGallery's XS (<480px) and SM (<992px) sizes follow the viewport.
  # Cap mobile sizes without enlarging thumbnails configured smaller than these.
  thumbnail_width="$thumbnail_size XS$((thumbnail_size < 120 ? thumbnail_size : 120)) SM$((thumbnail_size < 180 ? thumbnail_size : 180))"
  thumbnail_height=$thumbnail_width
  case "$thumbnail_display_mode" in
    cascading) thumbnail_height=auto ;;
    justified) thumbnail_width=auto ;;
  esac
  gallery_image_count=0
  if gallery_album_content_is_allowed "$album_rel"; then
    gallery_preload_metadata "$album_dir" "$album_rel" "$metadata_dir"
    gallery_preload_file_versions "$thumbs_dir/$album_rel"
    while IFS= read -r -d '' source; do sources+=("$source"); done < <(gallery_find_media_by_date "$album_dir" "$album_rel" "$metadata_dir")
  fi

  gallery_print_template album-start.html

  while IFS= read -r -d '' child; do
    child_name=${child%/}; child_name=${child_name##*/}
    gallery_album_is_visible "$album_rel/$child_name" || continue
    child_preview_url=$(gallery_nested_album_preview_url "$child" "$album_rel/$child_name" "$thumbs_dir")
    child_preview_url=$(gallery_html_escape "$child_preview_url")
    child_url="$gallery_output_url_prefix/albums/$(gallery_url_escape_path "$album_rel/$child_name").html"
    gallery_count_child_albums_to child_albums "$child" "$album_rel/$child_name"
    gallery_count_media_to child_photos "$child" "$album_rel/$child_name"
    gallery_print_template album-child.html "$child_url" "$child_preview_url" \
      "$child_albums" "$child_photos" "$(gallery_html_escape "$child_name")"
  done < <(gallery_find_child_albums "$album_dir")

  if ((${#sources[@]})); then
    gallery_id=$(printf '%s' "$album_rel" | cksum | awk '{print "gallery-" $1 "-" $2}')
    gallery_print_template items-start.html "$gallery_id" "$gallery_id" \
      "$thumbnail_width" "$thumbnail_height"
    item_index=0
    for source in "${sources[@]}"; do
      gallery_render_media_item "$source" "$album_dir" "$album_rel" "$thumbs_dir" \
        "$metadata_dir" "$item_index"
      item_index=$((item_index + 1))
    done
    gallery_print_template items-end.html
    gallery_metadata_cache_clear_album "$metadata_dir/$album_rel"
    gallery_file_version_cache=()
  fi

  gallery_print_template album-end.html
}

gallery_generate_nested_fragment() {
  local child=$1 child_rel=$2 thumbs_dir=$3 metadata_dir=$4 output_dir=$5 fragment_dir=$6
  local fragment_tmp fragment_path

  fragment_path="$fragment_dir/$child_rel.html"
  printf 'Generating album fragment: %s ...\n' "$child_rel"
  gallery_image_count=0
  if [[ -f "$fragment_path" ]] &&
    grep -qF -- "<!-- photina-fragment-version: $gallery_fragment_version -->" "$fragment_path" &&
    ! gallery_album_needs_regeneration "$child" "$child_rel" "$thumbs_dir" "$metadata_dir" "$fragment_path"; then
    gallery_write_nested_fragments "$child" "$child_rel" "$thumbs_dir" "$metadata_dir" "$output_dir" "$fragment_dir"
    return
  fi
  mkdir -p -- "$(dirname -- "$fragment_path")"
  fragment_tmp=$(mktemp "$(dirname -- "$fragment_path")/.fragment-XXXXXX")
  gallery_render_album "$child" "$child_rel" "$thumbs_dir" "$metadata_dir" "$output_dir" \
    "$thumbnail_size" "$thumbnail_display_mode" 3>&1 >"$fragment_tmp"
  mv -f -- "$fragment_tmp" "$fragment_path"
  gallery_write_nested_fragments "$child" "$child_rel" "$thumbs_dir" "$metadata_dir" "$output_dir" "$fragment_dir"
}

gallery_write_nested_fragments() {
  local album_dir=$1 album_rel=$2 thumbs_dir=$3 metadata_dir=$4 output_dir=$5 fragment_dir=$6
  local child child_name child_rel status=0 workers pid
  local -a pids=()
  workers=$(photina_core_count)
  (( workers > 5 )) && workers=5

  while IFS= read -r -d '' child; do
    child_name=${child%/}; child_name=${child_name##*/}
    child_rel="$album_rel/$child_name"
    gallery_album_is_visible "$child_rel" || continue
    while ((${#pids[@]} >= workers)); do
      if ! wait "${pids[0]}"; then status=1; fi
      pids=("${pids[@]:1}")
    done
    gallery_generate_nested_fragment "$child" "$child_rel" "$thumbs_dir" "$metadata_dir" \
      "$output_dir" "$fragment_dir" &
    pids+=("$!")
  done < <(gallery_find_child_albums "$album_dir")

  for pid in "${pids[@]}"; do
    if ! wait "$pid"; then status=1; fi
  done
  return "$status"
}
