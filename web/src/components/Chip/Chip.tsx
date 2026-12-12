import React from "react";

import "./Chip.scss";
import StopProp from "@/components/StopProp/StopProp";

interface ChipProps {
    children: React.ReactNode;
    onClick?: React.MouseEventHandler<HTMLDivElement>;
    style?: React.CSSProperties;
    shake?: boolean;
}

const Chip = ({ children, onClick, style, shake}: ChipProps) => {
    let className = "chip";
    if(shake){
        className += " shake";
    }
    return (
        <StopProp>
            <div className={className} onClick={onClick} style={style}>
                {children}
            </div>
        </StopProp>
    );
};
export default Chip;
