# ###################### kwxGO Bundle Packager ######################
#
# Stages the self-contained consumer bundle documented in
# docs/release-layout.md and writes it as a compressed tar archive with a
# sha256 sidecar. Runs in script mode:
#
#   cmake -DSTAGE_DIR=<dir> -DARCHIVE=<file.tar.gz> -DLANE=<lane-id> \
#         -DVERSION=<x.y.z> -DCOMMIT=<sha> -DGO_VERSION=<go version> \
#         -DWX_SOURCE_DIR=<repo>/wx \
#         -DKWXFFI_INCLUDE_DIR=<kwxFFI>/include \
#         -DWXALL_ARCHIVE=<repo>/lib/Release/libkwxall.a \
#         -DGOMOD=<repo>/go.mod \
#         -P cmake/MakeBundle.cmake
#
# Bundle tree:
#
#   kwxgo-bundle/
#   ├── wx/                   Go sources of the wx package
#   ├── kwxFFI/include/        kwxFFI C headers
#   ├── lib/Release/          libkwxall.a (merged archive)
#   ├── go.mod                module github.com/KeyWorksRW/kwxGO (for `replace`)
#   └── kwxgo-bundle.json     lane / version metadata the kwxgo CLI verifies

foreach(_required STAGE_DIR ARCHIVE LANE VERSION WX_SOURCE_DIR
                  KWXFFI_INCLUDE_DIR WXALL_ARCHIVE GOMOD)
    if(NOT DEFINED ${_required})
        message(FATAL_ERROR "MakeBundle: -D${_required}=<...> is required")
    endif()
endforeach()

foreach(_check "${WX_SOURCE_DIR}" "${KWXFFI_INCLUDE_DIR}" "${WXALL_ARCHIVE}" "${GOMOD}")
    if(NOT EXISTS "${_check}")
        message(FATAL_ERROR "MakeBundle: required input not found: ${_check}")
    endif()
endforeach()

if(NOT DEFINED COMMIT OR COMMIT STREQUAL "")
    execute_process(
        COMMAND git rev-parse HEAD
        WORKING_DIRECTORY "${CMAKE_CURRENT_LIST_DIR}"
        OUTPUT_VARIABLE _commit_out
        OUTPUT_STRIP_TRAILING_WHITESPACE
        ERROR_QUIET
        RESULT_VARIABLE _commit_rc
    )
    if(_commit_rc EQUAL 0)
        set(COMMIT "${_commit_out}")
    else()
        set(COMMIT "unknown")
    endif()
endif()

if(NOT DEFINED GO_VERSION OR GO_VERSION STREQUAL "")
    set(GO_VERSION "unknown")
endif()

# Stage from scratch so repeated runs do not carry stale files.
file(REMOVE_RECURSE "${STAGE_DIR}")
file(MAKE_DIRECTORY "${STAGE_DIR}/wx")
file(MAKE_DIRECTORY "${STAGE_DIR}/kwxFFI/include")
file(MAKE_DIRECTORY "${STAGE_DIR}/lib/Release")

# wx/*.go only: cmd/, examples/ and tests/ are not part of the Go module
# consumed through the replace directive.
file(GLOB _wx_files "${WX_SOURCE_DIR}/*.go")
list(LENGTH _wx_files _wx_count)
if(_wx_count EQUAL 0)
    message(FATAL_ERROR "MakeBundle: no Go files found in ${WX_SOURCE_DIR}")
endif()
foreach(_f IN LISTS _wx_files)
    file(COPY "${_f}" DESTINATION "${STAGE_DIR}/wx")
endforeach()
message(STATUS "MakeBundle: staged ${_wx_count} wx/*.go files")

file(COPY "${KWXFFI_INCLUDE_DIR}/" DESTINATION "${STAGE_DIR}/kwxFFI/include")
file(COPY "${WXALL_ARCHIVE}" DESTINATION "${STAGE_DIR}/lib/Release")
file(COPY "${GOMOD}" DESTINATION "${STAGE_DIR}")

# Normalize the bundled go.mod: it must declare the upstream module path so a
# consumer's `replace github.com/KeyWorksRW/kwxGO => <bundle>` resolves, and
# it must carry no /tmp or local replace of its own.
set(_gomod_path "${STAGE_DIR}/go.mod")
file(READ "${_gomod_path}" _gomod_content)
if(NOT _gomod_content MATCHES "module github.com/KeyWorksRW/kwxGO")
    message(FATAL_ERROR "MakeBundle: ${GOMOD} does not declare module github.com/KeyWorksRW/kwxGO")
endif()
file(WRITE "${_gomod_path}"
"module github.com/KeyWorksRW/kwxGO

go 1.21
")

string(TIMESTAMP _created "%Y-%m-%dT%H:%M:%SZ" UTC)
file(WRITE "${STAGE_DIR}/kwxgo-bundle.json"
"{
  \"lane\": \"${LANE}\",
  \"version\": \"${VERSION}\",
  \"commit\": \"${COMMIT}\",
  \"go_version\": \"${GO_VERSION}\",
  \"created_utc\": \"${_created}\"
}
")

get_filename_component(_archive_dir "${ARCHIVE}" DIRECTORY)
file(MAKE_DIRECTORY "${_archive_dir}")
file(REMOVE "${ARCHIVE}")

file(ARCHIVE_CREATE
    OUTPUT "${ARCHIVE}"
    PATHS wx kwxFFI lib go.mod kwxgo-bundle.json
    WORKING_DIRECTORY "${STAGE_DIR}"
    FORMAT gnutar
    COMPRESSION GZip
)

file(SIZE "${ARCHIVE}" _archive_size)
math(EXPR _archive_mb "${_archive_size} / 1048576")
file(SHA256 "${ARCHIVE}" _archive_sha)
get_filename_component(_archive_name "${ARCHIVE}" NAME)
file(WRITE "${ARCHIVE}.sha256" "${_archive_sha}  ${_archive_name}\n")

message(STATUS "MakeBundle: ${ARCHIVE}")
message(STATUS "  lane:    ${LANE}")
message(STATUS "  version: ${VERSION}")
message(STATUS "  size:    ${_archive_mb} MB (${_archive_size} bytes)")
message(STATUS "  sha256:  ${_archive_sha}")

# The stage directory is kept for inspection; it is small compared to the
# archive and lives under the build tree.
