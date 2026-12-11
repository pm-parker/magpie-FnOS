#!/usr/bin/env python3
"""Upgrade magpie on fnOS through the app-center RPC (what the web UI calls).

Flow, for an app that is already installed (install/task answers 10236
ErrCodeInstalledException for it, so the update endpoints are the only way):
  download/task   {packageSourceType: "file", path}        -> downloadTaskId
  download/status until status == 2                        -> packageType ("path")
  update/info     ?appName&updateVersion&packageType       -> fingerprint of a signed package
  update/task     {appName, packageType, updateVersion, systemParameters{signatureConfirmation,...}}
  update/status   {taskId} until done; then app/installed shows the new version.

Password comes from FNOS_PWD and is used for this login only.
"""
import json, os, sys, time

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from fnos_rpc import Client  # noqa: E402  (sets up HOST/PORT/USER from the environment)

APP = os.environ.get("FNOS_APP", "magpie")


def main(path: str) -> int:
    c = Client()
    c.login()
    print(f"    login ok (admin={c.admin})")

    task_id = c.download_task_file(path)
    print(f"    download task {task_id}")
    package_type = "path"
    st: dict = {}
    data: dict = {}
    for _ in range(120):
        st = c.download_status(task_id)
        data = st.get("data") or {}
        if data.get("packageType"):
            package_type = data["packageType"]
        status = data.get("status")
        if status == 2:
            break
        if status not in (None, 0, 1):
            raise RuntimeError(f"download task failed: {json.dumps(st, ensure_ascii=False)[:400]}")
        time.sleep(1)
    else:
        raise RuntimeError(f"download task never finished: {json.dumps(st, ensure_ascii=False)[:400]}")
    version = data.get("version")
    print(f"    package received: version={version} packageType={package_type}")

    # The version in the package is authoritative; fall back to the task's.
    info = c.http("GET", f"/v1/update/info?appName={APP}&updateVersion={version}&packageType={package_type}")[1]
    # A developer certificate the NAS has not trusted comes back as
    # status "invalid" / reason "certificate_rejected": the install still
    # goes through, but only if the task carries this fingerprint as
    # signatureConfirmation. Without it the task fails at once with
    # 10900 and an empty outputText, which is what it did.
    pv = (info.get("data") or {}).get("packageVerification") or {}
    fp = pv.get("fingerprint") or ""
    print(f"    update/info: code={info.get('code')} verification={pv.get('status')}/{pv.get('reason')} "
          f"fingerprint={'yes' if fp else 'none'} confirmation={'required' if pv.get('requiresConfirmation') else 'no'}")
    if pv.get("requiresConfirmation") and not fp:
        raise RuntimeError("update/info asks for a signature confirmation but gives no fingerprint")

    body = {
        "appName": APP,
        "packageType": package_type,
        "updateVersion": version,
        "systemParameters": {"agreedToProtocol": True, "immediateStart": True},
        "customParameters": [],
    }
    if fp:
        body["systemParameters"]["signatureConfirmation"] = fp
    code, r = c.http("POST", "/v1/update/task", body=body)
    print(f"    update/task: http={code} {json.dumps(r, ensure_ascii=False)[:300]}")
    if code != 200 or r.get("code") not in (0, None):
        return 1
    update_id = (r.get("data") or {}).get("taskId")

    last = None
    for _ in range(300):
        code, s = c.http("POST", "/v1/update/status", body={"taskId": update_id})
        d = s.get("data") or {}
        # status: 1 running, 2 done, 3 failed (the code is 10900 and the
        # reason is in outputText, which is only there on the failing reply)
        snap = (code, s.get("code"), d.get("status"), d.get("outputText"))
        if snap != last:
            print(f"    update/status: {json.dumps(s, ensure_ascii=False)[:600]}")
            last = snap
        if d.get("status") in (2, 3, 4, 5) or (s.get("code") not in (0, None) and s.get("code") != 10900):
            break
        time.sleep(0.5)

    code, inst = c.installed()
    for a in ((inst.get("data") or {}).get("list") or []):
        if (a.get("appName") or a.get("name")) == APP:
            print(f"    installed now: {APP} {a.get('version')} status={a.get('status')}")
            return 0 if a.get("version") == version else 2
    print(f"    {APP} not in installed list: {json.dumps(inst, ensure_ascii=False)[:300]}")
    return 2


if __name__ == "__main__":
    sys.exit(main(sys.argv[1]))
