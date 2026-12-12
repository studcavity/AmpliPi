import React from "react";
import PageHeader from "@/components/PageHeader/PageHeader";
import { useStatusStore } from "@/App";
import "./About.scss";
import type { FirmwareInfo } from "@/types";

interface AboutProps {
    onClose: () => void;
}

const About = ({ onClose }: AboutProps) => {
    const info = useStatusStore.getState().status!.info;

    const generateBoardVersionsString = (fw: FirmwareInfo[]) => {
        let temp_string = fw[1].version;
        for(let i = 2; i < fw.length; i++) {
            temp_string += ", ";
            temp_string += fw[i].version;
        }
        return temp_string;
    };

    return (
        <>
            <PageHeader title="About" onClose={onClose} />
            <div className="about-body">
                <a
                    target="_blank"
                    className="link"
                    href="http://www.amplipi.com" rel="noreferrer">
          AmpliPro ™
                </a>
                <br />
        by{" "}
                <a
                    target="_blank"
                    className="link"
                    href="http://www.micro-nova.com" rel="noreferrer">
          MicroNova
                </a>{" "}
        © {new Date(Date.now()).getFullYear()}
                <br />
        Version: {info.version}
                <br />
                {!info.is_streamer && ( <>
        Main Unit Firmware Version: {info.fw.length ? info.fw[0].version: "No Preamp"}
                    <br />
                </> ) }
                {info.fw.length > 1 && ( <>
        Expansion Unit Firmware Version{info.fw.length > 2? "s": ""}: {generateBoardVersionsString(info.fw)}
                    <br />
                </> ) }
        Latest: {info.latest_release}
                <br />
                {info.access_key && ( <>
        Access key: {info.access_key}
                    <br />
                </> ) }
                <div className="about-links">
          Links:
                    <a
                        target="_blank"
                        className="link"
                        href="/doc">
            Browsable API
                    </a>
                    <a
                        target="_blank"
                        className="link"
                        href="https://github.com/micro-nova/AmpliPi" rel="noreferrer">
            Github
                    </a>
                    <a
                        target="_blank"
                        className="link"
                        href="https://amplipi.discourse.group/" rel="noreferrer">
            Community
                    </a>
                    <a
                        target="_blank"
                        className="link"
                        href="https://www.amplipi.com/blog" rel="noreferrer">
            Blog
                    </a>
                    <a
                        target="_blank"
                        className="link"
                        href="https://github.com/micro-nova/AmpliPi/blob/main/COPYING" rel="noreferrer"
                    >
            License
                    </a>
                    <a
                        target="_blank"
                        className="link"
                        href={`http://${window.location.hostname}:19531/entries`} rel="noreferrer"
                    >
            Logs
                    </a>
                </div>
            </div>
        </>
    );
};

export default About;
