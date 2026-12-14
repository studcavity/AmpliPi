import React from "react";
import "../PageBody.scss";
import "../Config/Config.scss";

import PageHeader from "@/components/PageHeader/PageHeader";
import ConfigPanel from "../Config/ConfigPanels/ConfigTemplates/ConfigPanel";
import ResponseBar from "@/components/StatusBars/ResponseBar";
import Button from "@mui/material/Button/Button";
import Switch from "@mui/material/Switch/Switch";
import TextField from "@mui/material/TextField/TextField";

interface AdminProps {
    onClose: () => void;
}

const post = (url: string, body?: unknown) =>
    fetch(url, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: body === undefined ? undefined : JSON.stringify(body),
    });

function AdminPassword() {
    const [password, setPassword] = React.useState("");
    const [confirm, setConfirm] = React.useState("");
    const [loading, setLoading] = React.useState(false);
    const [response, setResponse] = React.useState<Response | null>(null);

    async function save() {
        setLoading(true);
        setResponse(await post("/api/admin/password", { password }));
        setPassword("");
        setConfirm("");
        setLoading(false);
    }

    return (
        <>
            <ConfigPanel
                title="Set Password"
                subheader={"Sets the password required to access the web app. Setting a password logs out any active sessions, and setting a blank password removes all password protection. This is not the system password shown on the screen on the front of your unit."}
                loading={loading}
            >
                <TextField label="Password" type="password" value={password} onChange={(e) => setPassword(e.target.value)} />
                <TextField label="Confirm Password" type="password" value={confirm} onChange={(e) => setConfirm(e.target.value)}
                    error={password !== confirm} helperText={password !== confirm ? "Passwords do not match!" : ""} />
                <Button disabled={password !== confirm} onClick={save}>Update Password</Button>
            </ConfigPanel>
            <ResponseBar successText="Password updated!" response={response} />
        </>
    );
}

function PersistLogs() {
    const [persist, setPersist] = React.useState(false);
    const [delay, setDelay] = React.useState("14");
    const [loading, setLoading] = React.useState(false);
    const [response, setResponse] = React.useState<Response | null>(null);

    React.useEffect(() => {
        fetch("/api/settings/persist_logs").then((r) => r.json()).then((d) => {
            setPersist(d.persist_logs);
            setDelay(String(d.auto_off_delay));
        }).catch(() => undefined);
    }, []);

    async function save() {
        setLoading(true);
        setResponse(await post("/api/settings/persist_logs", { persist_logs: persist, auto_off_delay: parseInt(delay, 10) || 0 }));
        setLoading(false);
    }

    return (
        <>
            <ConfigPanel
                title="Persist Logs"
                subheader={"Persist Logs saves logs to system storage instead of deleting them on reboot. To prevent wear on the eMMC flash storage, you may set an \"auto-off delay\" to disable persistence after X days (enter 0 to keep it on indefinitely, at risk of shortening system lifespan)."}
                loading={loading}
            >
                <Switch checked={persist} onChange={(e) => setPersist(e.target.checked)} inputProps={{ "aria-label": "Enable" }} />
                <TextField label="Auto Off Delay (days)" value={delay} onChange={(e) => setDelay(e.target.value)} />
                <Button onClick={save}>Save Persistence &amp; Delay</Button>
            </ConfigPanel>
            <ResponseBar successText="Log persistence saved!" response={response} />
        </>
    );
}

function Support() {
    const [endpoint, setEndpoint] = React.useState("");
    const [saved, setSaved] = React.useState("");
    const [loading, setLoading] = React.useState(false);
    const [response, setResponse] = React.useState<Response | null>(null);
    const [tunnel, setTunnel] = React.useState("");
    const valid = endpoint === "" || /^https:\/\/[^\s/?#]+(\/[^\s?#]*)?$/.test(endpoint);

    React.useEffect(() => {
        fetch("/api/settings/support_endpoint").then((r) => r.json()).then((d) => {
            setEndpoint(d.support_api_endpoint);
            setSaved(d.support_api_endpoint);
        }).catch(() => undefined);
    }, []);

    async function saveEndpoint() {
        setLoading(true);
        const resp = await post("/api/settings/support_endpoint", { support_api_endpoint: endpoint });
        if (resp.ok) {
            setSaved(endpoint);
        }
        setResponse(resp);
        setLoading(false);
    }

    async function requestTunnel() {
        setLoading(true);
        setTunnel("Requesting a support tunnel. This may take up to 60s.");
        const resp = await post("/api/support");
        setTunnel(await resp.text());
        setLoading(false);
    }

    return (
        <>
            <ConfigPanel
                title="Support Tunnel"
                subheader={"A support tunnel gives a support person remote access to this unit. It needs the URL of a support tunnel service (https://); leave it blank to disable support requests."}
                loading={loading}
            >
                <TextField label="Support service URL" value={endpoint} onChange={(e) => setEndpoint(e.target.value)}
                    error={!valid} helperText={valid ? "" : "Must be an https:// URL"} />
                <Button disabled={!valid || endpoint === saved} onClick={saveEndpoint}>Save URL</Button>
                {saved !== "" && <Button onClick={requestTunnel}>Request support tunnel</Button>}
                {tunnel && <pre>{tunnel}</pre>}
            </ConfigPanel>
            <ResponseBar successText="Support URL saved!" response={response} />
        </>
    );
}

export default function Admin(props: AdminProps) {
    const { onClose } = props;
    return (
        <div className="page-container">
            <PageHeader title="Admin" onClose={onClose} />
            <div className="page-body">
                <AdminPassword />
                <Support />
                <PersistLogs />
            </div>
        </div>
    );
}
