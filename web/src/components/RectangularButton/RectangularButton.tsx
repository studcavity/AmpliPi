import React from "react";
import "./RectangularButton.scss";

interface RectangularButtonProps {
    onClick: React.MouseEventHandler<HTMLDivElement>;
    large?: boolean;
    label: string;
}

export default function RectangularButton({onClick, large = false, label}: RectangularButtonProps){
    return(
        <div
            className={large ? "rectangular-button rectangular-button-large-font" : "rectangular-button rectangular-button-small-font"}
            onClick={onClick}
        >
            {label}
        </div>
    );
}
