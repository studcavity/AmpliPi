import React from "react";
import "../PageBody.scss";
import "./Config.scss";

import PageHeader from "@/components/PageHeader/PageHeader";

import UploadConfig from "./ConfigPanels/UploadConfig";
import DownloadConfig from "./ConfigPanels/DownloadConfig";
import FactoryConfig from "./ConfigPanels/FactoryConfig";
import LMSMode from "./ConfigPanels/LMSMode";
import HardwareReset from "./ConfigPanels/HardwareReset";
import AppRestart from "./ConfigPanels/AppRestart";
import HardwareReboot from "./ConfigPanels/HardwareReboot";
import HardwareShutdown from "./ConfigPanels/HardwareShutdown";

interface ConfigProps {
    onClose: () => void;
}

export default function Config(props: ConfigProps) {
    const { onClose } = props;
    return (
        <div className="page-container">
            <PageHeader title="Config" onClose={onClose} />
            <div className="page-body">
                <UploadConfig />

                <DownloadConfig />

                <FactoryConfig />

                <LMSMode />

                <HardwareReset />

                <AppRestart />

                <HardwareReboot />

                <HardwareShutdown />
            </div>
        </div>
    );
}
