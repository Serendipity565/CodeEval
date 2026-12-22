import java.util.ArrayList;
import java.util.Arrays;
import java.util.Scanner;

public class Main {
    public static void main(String[] args) {
        Scanner sc = new Scanner(System.in);
        int total = Integer.parseInt(sc.nextLine());
        for (int i = 0; i < total; i++) {
            String[] size = sc.nextLine().split(" ");
            String[] pri = sc.nextLine().split(" ");
            int[] prisort = new int[pri.length];
            for (int j = 0; j<pri.length;j++){
                prisort[j] = Integer.parseInt(pri[j]);
            }
            int con = 0;
            for (int j = 1; j<prisort.length; j++){
                for (int k =0; k<j;k++){
                    if (prisort[j]>prisort[k]){
                        con++;
                    }
                }
            }
            System.out.println(con);
        }

    }
}

