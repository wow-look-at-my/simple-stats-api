# Builds stats-api-seccomp.json from docker's default profile (moby
# profiles/seccomp/default.json at the running engine's tag):
#   jq -f deploy/stats-api-seccomp.jq default.json > deploy/stats-api-seccomp.json
#
# stats-api holds CAP_SYS_ADMIN for fanotify filesystem marks and
# CAP_DAC_READ_SEARCH for open_by_handle_at. Docker's default profile opens
# mount, setns, unshare, bpf and more to any container with CAP_SYS_ADMIN, so
# this drops that whole group, keeps clone's namespace-flag block on, removes
# ptrace and xattr writes, and allows the three fanotify calls only with the
# exact flags volwatch.go passes. A change to those flags has to change here.

def eq($i; $v): {index: $i, value: $v, op: "SCMP_CMP_EQ"};
def only($name; $args): {names: [$name], action: "SCMP_ACT_ALLOW", args: $args};

.syscalls |= (
  map(select(((.includes.caps // []) | index("CAP_SYS_ADMIN")) == null))
  | map(select(.names != ["open_by_handle_at"]))
  | map(.names -= ["fanotify_mark", "ptrace", "process_vm_readv", "process_vm_writev",
                   "setxattr", "lsetxattr", "fsetxattr", "removexattr", "lremovexattr", "fremovexattr"])
  | map(select(.names != []))
  | map(if .excludes.caps == ["CAP_SYS_ADMIN"] or ((.excludes.caps // []) | index("CAP_SYS_ADMIN")) != null
        then .excludes |= del(.caps) else . end)
)
| .syscalls += [
    # FAN_CLASS_NOTIF|FAN_CLOEXEC|FAN_NONBLOCK|FAN_REPORT_DFID_NAME
    only("fanotify_init"; [eq(0; 3075)]),
    # FAN_MARK_ADD|FAN_MARK_FILESYSTEM
    only("fanotify_mark"; [eq(1; 257)]),
    # O_PATH|O_CLOEXEC
    only("open_by_handle_at"; [eq(2; 2621440)])
  ]
